package search

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/zendra/bookcabin_project/model"
	"github.com/zendra/bookcabin_project/service/aggregator"
)

var (
	quiet = slog.New(slog.NewTextHandler(io.Discard, nil))
	wib   = time.FixedZone("WIB", 7*3600)
	wita  = time.FixedZone("WITA", 8*3600)
)

// flight builds a valid direct CGK→DPS economy flight on 2025-12-15.
// depart is the local Jakarta time "HH:MM", dur the total duration.
func flight(num, provider string, price int64, depart string, dur time.Duration) model.Flight {
	dep, _ := time.ParseInLocation("2006-01-02 15:04", "2025-12-15 "+depart, wib)
	arr := dep.Add(dur).In(wita)
	f := model.Flight{
		Provider:       provider,
		Airline:        model.Airline{Name: "Garuda Indonesia", Code: num[:2]},
		FlightNumber:   num,
		Departure:      model.Endpoint{Airport: "CGK", City: "Jakarta", Time: dep},
		Arrival:        model.Endpoint{Airport: "DPS", City: "Denpasar", Time: arr},
		Price:          model.Money{Amount: price, Currency: "IDR"},
		AvailableSeats: 10,
		CabinClass:     model.CabinEconomy,
		Amenities:      []string{},
		Segments: []model.Segment{{
			FlightNumber: num,
			Departure:    model.SegmentPoint{Airport: "CGK", Time: &dep},
			Arrival:      model.SegmentPoint{Airport: "DPS", Time: &arr},
		}},
	}
	f.ID = f.GenerateID()
	f.Duration = f.CountTotalDuration()
	f.Stops = f.CountStops()
	return f
}

// returnFlight builds a valid direct DPS→CGK economy flight on 2025-12-20.
// depart is the local Denpasar time "HH:MM", dur the total duration.
func returnFlight(num, provider string, price int64, depart string, dur time.Duration) model.Flight {
	dep, _ := time.ParseInLocation("2006-01-02 15:04", "2025-12-20 "+depart, wita)
	arr := dep.Add(dur).In(wib)
	f := flight(num, provider, price, "06:00", dur)
	f.Departure = model.Endpoint{Airport: "DPS", City: "Denpasar", Time: dep}
	f.Arrival = model.Endpoint{Airport: "CGK", City: "Jakarta", Time: arr}
	f.Segments = []model.Segment{{
		FlightNumber: num,
		Departure:    model.SegmentPoint{Airport: "DPS", Time: &dep},
		Arrival:      model.SegmentPoint{Airport: "CGK", Time: &arr},
	}}
	return f
}

// withStop turns f into a through flight via SUB (times at the stop unknown).
func withStop(f model.Flight) model.Flight {
	layover := 45 * time.Minute
	dep, arr := f.Departure.Time, f.Arrival.Time
	f.Segments = []model.Segment{
		{FlightNumber: f.FlightNumber, Departure: model.SegmentPoint{Airport: "CGK", Time: &dep}, Arrival: model.SegmentPoint{Airport: "SUB"}},
		{FlightNumber: f.FlightNumber, Departure: model.SegmentPoint{Airport: "SUB"}, Arrival: model.SegmentPoint{Airport: "DPS", Time: &arr}, Layover: &layover},
	}
	f.Stops = f.CountStops()
	return f
}

func ids(fs []model.Flight) string {
	var s []string
	for _, f := range fs {
		s = append(s, f.ID)
	}
	return strings.Join(s, ",")
}

func ptr[T any](v T) *T { return &v }

// ---- validation ----

func TestCheckFlight(t *testing.T) {
	ok := flight("GA400", "Garuda", 1000000, "06:00", 2*time.Hour)

	tests := []struct {
		name    string
		change  func(f *model.Flight)
		wantErr string // "" = valid
	}{
		{"valid direct", func(*model.Flight) {}, ""},
		{"valid through flight with unknown stop times", func(f *model.Flight) { *f = withStop(*f) }, ""},
		{"arrival before departure", func(f *model.Flight) { f.Arrival.Time = f.Departure.Time.Add(-time.Hour) }, "arrival is not after departure"},
		{"arrival equals departure", func(f *model.Flight) { f.Arrival.Time = f.Departure.Time }, "arrival is not after departure"},
		{"zero price", func(f *model.Flight) { f.Price.Amount = 0 }, "not positive"},
		{"negative seats", func(f *model.Flight) { f.AvailableSeats = -1 }, "negative"},
		{"same origin and destination", func(f *model.Flight) { f.Arrival.Airport = "CGK" }, "the same"},
		{"unknown airport", func(f *model.Flight) { f.Arrival.Airport = "XXX"; f.Segments[0].Arrival.Airport = "XXX" }, `unknown airport "XXX"`},
		{"no segments", func(f *model.Flight) { f.Segments = nil }, "no segments"},
		{"first segment wrong origin", func(f *model.Flight) { f.Segments[0].Departure.Airport = "HLP" }, "first segment"},
		{"last segment wrong destination", func(f *model.Flight) { f.Segments[0].Arrival.Airport = "SUB" }, "last segment"},
		{"segments don't chain", func(f *model.Flight) {
			*f = withStop(*f)
			f.Segments[1].Departure.Airport = "UPG"
		}, "segment 1 arrives at SUB but segment 2 leaves from UPG"},
		{"segment times go backwards", func(f *model.Flight) {
			late := f.Arrival.Time.Add(time.Hour)
			f.Segments[0].Departure.Time = &late
		}, "backwards"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := ok
			f.Segments = append([]model.Segment(nil), ok.Segments...)
			tt.change(&f)
			err := checkFlight(f)
			if tt.wantErr == "" {
				if err != nil {
					t.Errorf("want valid, got %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Errorf("err = %v, want it to contain %q", err, tt.wantErr)
			}
		})
	}
}

func TestValidate_DropsAndCounts(t *testing.T) {
	good := flight("GA400", "Garuda", 1000000, "06:00", 2*time.Hour)
	bad := flight("GA410", "Garuda", 0, "07:00", 2*time.Hour)
	valid, invalid := validate(quiet, []model.Flight{good, bad, good})
	if len(valid) != 2 || invalid != 1 {
		t.Errorf("valid = %d, invalid = %d; want 2, 1", len(valid), invalid)
	}
}

// ---- filters ----

func TestMatchesSearch(t *testing.T) {
	q := model.SearchQuery{
		Origin: "CGK", Destination: "DPS",
		DepartureDate: model.Date{Year: 2025, Month: 12, Day: 15},
		Passengers:    2, CabinClass: model.CabinEconomy,
	}
	base := flight("GA400", "Garuda", 1000000, "06:00", 2*time.Hour)

	tests := []struct {
		name   string
		change func(f *model.Flight)
		want   bool
	}{
		{"matches", func(*model.Flight) {}, true},
		{"other origin", func(f *model.Flight) { f.Departure.Airport = "HLP" }, false},
		{"other destination", func(f *model.Flight) { f.Arrival.Airport = "SUB" }, false},
		{"other cabin", func(f *model.Flight) { f.CabinClass = model.CabinBusiness }, false},
		{"exactly enough seats", func(f *model.Flight) { f.AvailableSeats = 2 }, true},
		{"too few seats", func(f *model.Flight) { f.AvailableSeats = 1 }, false},
		{"other day", func(f *model.Flight) { f.Departure.Time = f.Departure.Time.AddDate(0, 0, 1) }, false},
		{
			// 23:30 WIB on the 15th is 00:30 WITA on the 16th: the local departure date counts.
			"local date, not UTC or another zone",
			func(f *model.Flight) { f.Departure.Time = time.Date(2025, 12, 15, 23, 30, 0, 0, wib) },
			true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := base
			tt.change(&f)
			if got := matchesSearch(f, q); got != tt.want {
				t.Errorf("matchesSearch = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestMatchesFilters(t *testing.T) {
	// GA400: 06:00 WIB → 09:00 WITA (2h), 1.000.000, direct.
	direct := flight("GA400", "Garuda", 1000000, "06:00", 2*time.Hour)
	oneStop := withStop(direct)

	tests := []struct {
		name    string
		flight  model.Flight
		filters model.Filters
		want    bool
	}{
		{"no filters", direct, model.Filters{}, true},
		{"min price inclusive", direct, model.Filters{MinPrice: ptr[int64](1000000)}, true},
		{"below min price", direct, model.Filters{MinPrice: ptr[int64](1000001)}, false},
		{"max price inclusive", direct, model.Filters{MaxPrice: ptr[int64](1000000)}, true},
		{"above max price", direct, model.Filters{MaxPrice: ptr[int64](999999)}, false},
		{"max stops 0 keeps direct", direct, model.Filters{MaxStops: ptr(0)}, true},
		{"max stops 0 drops one stop", oneStop, model.Filters{MaxStops: ptr(0)}, false},
		{"max stops 1 keeps one stop", oneStop, model.Filters{MaxStops: ptr(1)}, true},
		{"departure window, local time", direct, model.Filters{Departure: &model.TimeWindow{From: 6 * 60, To: 12 * 60}}, true},
		{"departure outside window", direct, model.Filters{Departure: &model.TimeWindow{From: 7 * 60, To: 12 * 60}}, false},
		// Arrival is 09:00 at DPS local time (WITA), which would be 08:00 in Jakarta time.
		{"arrival window uses the arrival airport's time", direct, model.Filters{Arrival: &model.TimeWindow{From: 9 * 60, To: 9 * 60}}, true},
		{"arrival outside window", direct, model.Filters{Arrival: &model.TimeWindow{From: 8 * 60, To: 8*60 + 59}}, false},
		{"max duration inclusive", direct, model.Filters{MaxDuration: ptr(2 * time.Hour)}, true},
		{"over max duration", direct, model.Filters{MaxDuration: ptr(119 * time.Minute)}, false},
		{"airline by code, any case", direct, model.Filters{Airlines: []string{"ga"}}, true},
		{"airline by name, any case", direct, model.Filters{Airlines: []string{"Lion Air", "garuda indonesia"}}, true},
		{"other airline", direct, model.Filters{Airlines: []string{"JT", "Lion Air"}}, false},
		{"all filters together", direct, model.Filters{
			MinPrice: ptr[int64](500000), MaxPrice: ptr[int64](1500000), MaxStops: ptr(0),
			Departure: &model.TimeWindow{From: 0, To: 1439}, Airlines: []string{"GA"}, MaxDuration: ptr(3 * time.Hour),
		}, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := matchesFilters(tt.flight, tt.filters); got != tt.want {
				t.Errorf("matchesFilters = %v, want %v", got, tt.want)
			}
		})
	}
}

// ---- dedup ----

func TestDedup(t *testing.T) {
	a := flight("GA400", "ProviderA", 1200000, "06:00", 2*time.Hour)
	b := flight("GA400", "ProviderB", 1000000, "06:00", 2*time.Hour)    // same flight, cheaper
	c := flight("GA400", "ProviderC", 1100000, "06:00", 2*time.Hour)    // same flight, middle
	later := flight("GA400", "ProviderA", 900000, "18:00", 2*time.Hour) // same number, other departure
	other := flight("JT740", "Lion", 950000, "06:00", 2*time.Hour)

	got := dedup([]model.Flight{a, other, b, c, later})

	if ids(got) != "GA400_ProviderB,JT740_Lion,GA400_ProviderA" {
		t.Fatalf("flights = %s", ids(got))
	}
	offers := got[0].Offers
	if len(offers) != 2 || offers[0].Provider != "ProviderC" || offers[1].Provider != "ProviderA" {
		t.Errorf("offers = %+v, want ProviderC then ProviderA (cheapest first)", offers)
	}
	if offers[1].Price.Amount != 1200000 || offers[1].AvailableSeats != 10 {
		t.Errorf("offer = %+v", offers[1])
	}
	if len(got[1].Offers) != 0 || len(got[2].Offers) != 0 {
		t.Error("unique flights must have no offers")
	}
}

func TestDedup_SameInstantDifferentZone(t *testing.T) {
	a := flight("GA400", "ProviderA", 1000000, "06:00", 2*time.Hour)
	b := a
	b.Provider, b.Price.Amount = "ProviderB", 1000000
	b.Departure.Time = a.Departure.Time.UTC() // same instant, another zone
	got := dedup([]model.Flight{a, b})
	if len(got) != 1 || got[0].Provider != "ProviderA" {
		t.Errorf("want 1 flight from ProviderA (first wins a tie), got %s", ids(got))
	}
}

// ---- ranking ----

func TestRank(t *testing.T) {
	w := RankingWeights{Price: 0.8, Duration: 0.15, Stops: 0.05}
	cheap := flight("AA1", "P", 500000, "06:00", 4*time.Hour)             // best price, worst duration, direct
	fast := flight("BB1", "P", 1500000, "06:00", 2*time.Hour)             // worst price, best duration, direct
	middle := withStop(flight("CC1", "P", 1000000, "06:00", 3*time.Hour)) // middle price and duration, most stops

	flights := []model.Flight{cheap, fast, middle}
	rank(flights, w)

	want := []float64{
		100 * (1 - (0.8*0 + 0.15*1 + 0.05*0)),     // 85
		100 * (1 - (0.8*1 + 0.15*0 + 0.05*0)),     // 20
		100 * (1 - (0.8*0.5 + 0.15*0.5 + 0.05*1)), // 47.5
	}
	for i, f := range flights {
		if math.Abs(f.Score-want[i]) > 1e-9 {
			t.Errorf("%s: score = %v, want %v", f.ID, f.Score, want[i])
		}
	}
}

func TestRank_AllEqualScores100(t *testing.T) {
	flights := []model.Flight{
		flight("AA1", "P", 500000, "06:00", 2*time.Hour),
		flight("BB1", "P", 500000, "09:00", 2*time.Hour),
	}
	rank(flights, RankingWeights{Price: 0.8, Duration: 0.15, Stops: 0.05})
	for _, f := range flights {
		if f.Score != 100 {
			t.Errorf("%s: score = %v, want 100", f.ID, f.Score)
		}
	}
	rank(nil, RankingWeights{}) // must not panic
}

// ---- sort ----

func TestSortFlights(t *testing.T) {
	a := flight("AA1", "P", 800000, "09:00", 3*time.Hour)  // arr 12:00 WIB
	b := flight("BB1", "P", 500000, "07:00", 4*time.Hour)  // arr 11:00 WIB
	c := flight("CC1", "P", 1200000, "06:00", 1*time.Hour) // arr 07:00 WIB
	d := flight("DD1", "P", 500000, "06:00", 2*time.Hour)  // arr 08:00 WIB, same price as b
	a.Score, b.Score, c.Score, d.Score = 60, 80, 20, 80

	tests := []struct {
		by   model.SortOption
		want string
	}{
		{model.SortBestValue, "DD1_P,BB1_P,AA1_P,CC1_P"}, // b and d tie on score → price ties → earlier departure
		{"", "DD1_P,BB1_P,AA1_P,CC1_P"},                  // empty means best value
		{model.SortPriceAsc, "DD1_P,BB1_P,AA1_P,CC1_P"},
		{model.SortPriceDesc, "CC1_P,AA1_P,DD1_P,BB1_P"},
		{model.SortDurationAsc, "CC1_P,DD1_P,AA1_P,BB1_P"},
		{model.SortDurationDesc, "BB1_P,AA1_P,DD1_P,CC1_P"},
		{model.SortDepartureAsc, "DD1_P,CC1_P,BB1_P,AA1_P"}, // c and d both 06:00 → cheaper first
		{model.SortDepartureDesc, "AA1_P,BB1_P,DD1_P,CC1_P"},
		{model.SortArrivalAsc, "CC1_P,DD1_P,BB1_P,AA1_P"},
		{model.SortArrivalDesc, "AA1_P,BB1_P,DD1_P,CC1_P"},
	}
	for _, tt := range tests {
		t.Run(string(tt.by), func(t *testing.T) {
			flights := []model.Flight{a, b, c, d}
			sortFlights(flights, tt.by)
			if got := ids(flights); got != tt.want {
				t.Errorf("got %s, want %s", got, tt.want)
			}
		})
	}
}

// ---- Service ----

type fakeAggregator struct{ result aggregator.Result }

func (f fakeAggregator) Search(context.Context, model.SearchQuery) aggregator.Result { return f.result }

// searchQuery is a one-way CGK → DPS search on 2025-12-15.
func searchQuery() model.SearchQuery {
	return model.SearchQuery{
		Origin: "CGK", Destination: "DPS", DepartureDate: model.Date{Year: 2025, Month: 12, Day: 15},
		Passengers: 1, CabinClass: model.CabinEconomy, Sort: model.SortPriceAsc,
	}
}

// returnQuery is a one-way DPS → CGK search on 2025-12-20.
func returnQuery() model.SearchQuery {
	q := searchQuery()
	q.Origin, q.Destination, q.DepartureDate = "DPS", "CGK", model.Date{Year: 2025, Month: 12, Day: 20}
	return q
}

func TestSearch_Pipeline(t *testing.T) {
	cheapA := flight("GA400", "ProviderA", 900000, "06:00", 2*time.Hour)
	sameB := flight("GA400", "ProviderB", 1000000, "06:00", 2*time.Hour)
	invalid := flight("GA410", "ProviderA", 0, "07:00", 2*time.Hour)
	business := flight("GA420", "ProviderA", 3000000, "08:00", 2*time.Hour)
	business.CabinClass = model.CabinBusiness
	expensive := flight("JT740", "ProviderB", 2000000, "09:00", 2*time.Hour)

	agg := fakeAggregator{aggregator.Result{
		Flights: []model.Flight{cheapA, invalid, business, sameB, expensive},
		Providers: []aggregator.ProviderResult{
			{Name: "ProviderA"}, {Name: "ProviderB"}, {Name: "ProviderC", Err: errors.New("down")},
		},
	}}
	q := searchQuery()
	q.Filters.MaxPrice = ptr[int64](1500000)

	got, err := New(agg, RankingWeights{Price: 1}, quiet).Search(context.Background(), q)
	if err != nil {
		t.Fatal(err)
	}
	// invalid → dropped; business → other cabin; GA400 merged; JT740 → over max price.
	if ids(got.Flights) != "GA400_ProviderA" {
		t.Fatalf("flights = %s", ids(got.Flights))
	}
	if offers := got.Flights[0].Offers; len(offers) != 1 || offers[0].Provider != "ProviderB" {
		t.Errorf("offers = %+v", offers)
	}
	if got.Flights[0].Score != 100 {
		t.Errorf("score = %v, want 100 (only result)", got.Flights[0].Score)
	}
	m := got.Metadata
	if m.TotalResults != 1 || m.ProvidersQueried != 3 || m.ProvidersSucceeded != 2 || m.ProvidersFailed != 1 || m.InvalidFlights != 1 || m.CacheHit {
		t.Errorf("metadata = %+v", m)
	}
}

func TestSearch_CheaperOfferInOtherCabinDoesNotHideTheMatch(t *testing.T) {
	// Provider A's business fare is filtered out before dedup, so it can't become the main result.
	economy := flight("GA400", "ProviderB", 1000000, "06:00", 2*time.Hour)
	business := flight("GA400", "ProviderA", 500000, "06:00", 2*time.Hour)
	business.CabinClass = model.CabinBusiness

	agg := fakeAggregator{aggregator.Result{
		Flights:   []model.Flight{business, economy},
		Providers: []aggregator.ProviderResult{{Name: "ProviderA"}, {Name: "ProviderB"}},
	}}
	got, err := New(agg, RankingWeights{Price: 1}, quiet).Search(context.Background(), searchQuery())
	if err != nil || ids(got.Flights) != "GA400_ProviderB" || len(got.Flights[0].Offers) != 0 {
		t.Errorf("err = %v, flights = %s", err, ids(got.Flights))
	}
}

func TestSearch_Errors(t *testing.T) {
	allFailed := fakeAggregator{aggregator.Result{Providers: []aggregator.ProviderResult{
		{Name: "A", Err: errors.New("down")}, {Name: "B", Err: errors.New("down")},
	}}}
	if _, err := New(allFailed, RankingWeights{}, quiet).Search(context.Background(), searchQuery()); !errors.Is(err, ErrAllProvidersFailed) {
		t.Errorf("all failed: err = %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	ok := fakeAggregator{aggregator.Result{Providers: []aggregator.ProviderResult{{Name: "A"}}}}
	if _, err := New(ok, RankingWeights{}, quiet).Search(ctx, searchQuery()); !errors.Is(err, context.Canceled) {
		t.Errorf("canceled: err = %v", err)
	}

	none := fakeAggregator{aggregator.Result{Providers: []aggregator.ProviderResult{{Name: "A"}}}}
	got, err := New(none, RankingWeights{}, quiet).Search(context.Background(), searchQuery())
	if err != nil || got.Flights == nil || len(got.Flights) != 0 {
		t.Errorf("no flights: err = %v, flights = %#v (want empty, not nil)", err, got.Flights)
	}
}

// ---- SearchMulti ----

// routeAggregator returns a different result for each origin.
type routeAggregator map[string]aggregator.Result

func (r routeAggregator) Search(_ context.Context, q model.SearchQuery) aggregator.Result {
	return r[q.Origin]
}

func TestSearchMulti_RoundTrip(t *testing.T) {
	out := flight("GA400", "ProviderA", 1000000, "06:00", 2*time.Hour)
	backA := returnFlight("GA401", "ProviderA", 1200000, "10:00", 2*time.Hour)
	backB := returnFlight("JT741", "ProviderB", 900000, "09:00", 2*time.Hour)

	// Like the mock, every provider returns both directions; each search keeps its own route and date.
	agg := fakeAggregator{aggregator.Result{
		Flights:   []model.Flight{out, backA, backB},
		Providers: []aggregator.ProviderResult{{Name: "ProviderA"}, {Name: "ProviderB"}},
	}}
	queries := []model.SearchQuery{searchQuery(), returnQuery()}
	got, err := New(agg, RankingWeights{Price: 1}, quiet).SearchMulti(context.Background(), queries)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("results = %d, want 2 (outbound, return)", len(got))
	}
	if ids(got[0].Flights) != "GA400_ProviderA" {
		t.Errorf("outbound = %s", ids(got[0].Flights))
	}
	if ids(got[1].Flights) != "JT741_ProviderB,GA401_ProviderA" { // price_asc
		t.Errorf("return = %s", ids(got[1].Flights))
	}
	if got[1].Metadata.TotalResults != 2 {
		t.Errorf("return metadata = %+v", got[1].Metadata)
	}
}

func TestSearchMulti_KeepsOrder(t *testing.T) {
	out := flight("GA400", "ProviderA", 1000000, "06:00", 2*time.Hour)
	back := returnFlight("GA401", "ProviderA", 1200000, "10:00", 2*time.Hour)
	agg := fakeAggregator{aggregator.Result{
		Flights:   []model.Flight{out, back},
		Providers: []aggregator.ProviderResult{{Name: "ProviderA"}},
	}}
	third := searchQuery()
	third.DepartureDate.Day = 22 // no flights that day
	queries := []model.SearchQuery{searchQuery(), returnQuery(), third}

	got, err := New(agg, RankingWeights{Price: 1}, quiet).SearchMulti(context.Background(), queries)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"GA400_ProviderA", "GA401_ProviderA", ""}
	if len(got) != len(want) {
		t.Fatalf("results = %d, want %d", len(got), len(want))
	}
	for i, res := range got {
		if ids(res.Flights) != want[i] {
			t.Errorf("result %d flights = %s, want %s", i, ids(res.Flights), want[i])
		}
	}
}

func TestSearchMulti_FailsWhenOneSearchFails(t *testing.T) {
	ok := aggregator.Result{
		Flights:   []model.Flight{flight("GA400", "ProviderA", 1000000, "06:00", 2*time.Hour)},
		Providers: []aggregator.ProviderResult{{Name: "ProviderA"}},
	}
	failed := aggregator.Result{Providers: []aggregator.ProviderResult{{Name: "ProviderA", Err: errors.New("down")}}}
	queries := []model.SearchQuery{searchQuery(), returnQuery()}

	returnFails := routeAggregator{"CGK": ok, "DPS": failed}
	if _, err := New(returnFails, RankingWeights{}, quiet).SearchMulti(context.Background(), queries); !errors.Is(err, ErrAllProvidersFailed) {
		t.Errorf("return failed: err = %v", err)
	}
	outboundFails := routeAggregator{"CGK": failed, "DPS": ok}
	if _, err := New(outboundFails, RankingWeights{}, quiet).SearchMulti(context.Background(), queries); !errors.Is(err, ErrAllProvidersFailed) {
		t.Errorf("outbound failed: err = %v", err)
	}
}
