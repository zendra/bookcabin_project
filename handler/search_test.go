package handler

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/zendra/bookcabin_project/middleware"
	"github.com/zendra/bookcabin_project/model"
	searchservice "github.com/zendra/bookcabin_project/service/search"
)

var quiet = slog.New(slog.NewTextHandler(io.Discard, nil))

const (
	searchPath = "/api/v1/flights/search"
	multiPath  = "/api/v1/flights/search/multi"
)

// fakeSearcher records the queries it got and returns fixed answers.
type fakeSearcher struct {
	got      model.SearchQuery
	gotMulti []model.SearchQuery
	res      searchservice.Result
	multi    []searchservice.Result // nil → one empty result per query
	err      error
}

func (f *fakeSearcher) Search(_ context.Context, q model.SearchQuery) (searchservice.Result, error) {
	f.got = q
	return f.res, f.err
}

func (f *fakeSearcher) SearchMulti(_ context.Context, queries []model.SearchQuery) ([]searchservice.Result, error) {
	f.gotMulti = queries
	if f.err != nil {
		return nil, f.err
	}
	if f.multi == nil {
		return make([]searchservice.Result, len(queries)), nil
	}
	return f.multi, nil
}

// serve sends one request to path through the same middleware chain as main.go.
func serve(t *testing.T, s SearchService, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	mux := http.NewServeMux()
	New(s, quiet).Register(mux)
	h := middleware.Chain(mux, middleware.RequestID, middleware.AccessLog(quiet), middleware.Recover(quiet))

	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func decode[T any](t *testing.T, rec *httptest.ResponseRecorder) T {
	t.Helper()
	var v T
	if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil {
		t.Fatalf("response is not JSON: %v\n%s", err, rec.Body.String())
	}
	return v
}

const briefRequest = `{"origin":"CGK","destination":"DPS","departureDate":"2025-12-15","returnDate":null,"passengers":1,"cabinClass":"economy"}`

// date parses "YYYY-MM-DD" for the expected queries.
func date(s string) model.Date {
	d, _ := model.ParseDate(s)
	return d
}

func TestSearch_BriefRequestUsesDefaults(t *testing.T) {
	s := &fakeSearcher{}
	rec := serve(t, s, http.MethodPost, searchPath, `{"origin":" cgk ","destination":"dps","departureDate":"2025-12-15"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body)
	}
	q := s.got
	if q.Origin != "CGK" || q.Destination != "DPS" || q.DepartureDate != date("2025-12-15") {
		t.Errorf("route = %s → %s on %s", q.Origin, q.Destination, q.DepartureDate)
	}
	if q.Passengers != 1 || q.CabinClass != model.CabinEconomy || q.Sort != model.SortBestValue {
		t.Errorf("defaults = %+v", q)
	}
	if rec.Header().Get(middleware.HeaderRequestID) == "" {
		t.Error("response must carry X-Request-ID")
	}
}

func TestSearch_ReturnDateNullOrEmptyIsAccepted(t *testing.T) {
	for _, rd := range []string{`null`, `""`} {
		body := `{"origin":"CGK","destination":"DPS","departureDate":"2025-12-15","returnDate":` + rd + `}`
		if rec := serve(t, &fakeSearcher{}, http.MethodPost, searchPath, body); rec.Code != http.StatusOK {
			t.Errorf("returnDate %s: status = %d: %s", rd, rec.Code, rec.Body)
		}
	}
}

func TestSearch_FiltersAreConverted(t *testing.T) {
	s := &fakeSearcher{}
	body := `{"origin":"CGK","destination":"DPS","departureDate":"2025-12-15","passengers":2,"cabinClass":"Business",
		"sort":"PRICE_ASC",
		"filters":{"minPrice":500000,"maxPrice":1500000,"maxStops":0,"departureTimeFrom":"06:00","departureTimeTo":"12:00",
		"arrivalTimeTo":"20:30","airlines":["GA"," ","Lion Air"],"maxDurationMinutes":180}}`
	rec := serve(t, s, http.MethodPost, searchPath, body)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body)
	}
	q, f := s.got, s.got.Filters
	if q.Passengers != 2 || q.CabinClass != model.CabinBusiness || q.Sort != model.SortPriceAsc {
		t.Errorf("query = %+v", q)
	}
	if *f.MinPrice != 500000 || *f.MaxPrice != 1500000 || *f.MaxStops != 0 || *f.MaxDuration != 3*time.Hour {
		t.Errorf("filters = %+v", f)
	}
	if *f.Departure != (model.TimeWindow{From: 360, To: 720}) {
		t.Errorf("departure window = %+v", *f.Departure)
	}
	if *f.Arrival != (model.TimeWindow{From: 0, To: 20*60 + 30}) {
		t.Errorf("arrival window = %+v, want open start", *f.Arrival)
	}
	if strings.Join(f.Airlines, "|") != "GA|Lion Air" {
		t.Errorf("airlines = %q (blank entries dropped)", f.Airlines)
	}
}

// checkBadRequest checks a 400 that names wantField (or, when wantField is "", only the message).
func checkBadRequest(t *testing.T, rec *httptest.ResponseRecorder, wantField, wantMsg string) {
	t.Helper()
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400: %s", rec.Code, rec.Body)
	}
	e := decode[ErrorBody](t, rec).Error
	if e.Code != "invalid_request" || e.RequestID == "" || e.RequestID != rec.Header().Get(middleware.HeaderRequestID) {
		t.Errorf("error = %+v", e)
	}
	if wantField == "" {
		if !strings.Contains(e.Message, wantMsg) {
			t.Errorf("message = %q, want it to contain %q", e.Message, wantMsg)
		}
		return
	}
	for _, f := range e.Fields {
		if f.Field == wantField && strings.Contains(f.Message, wantMsg) {
			return
		}
	}
	t.Errorf("fields = %+v, want %s: ...%s...", e.Fields, wantField, wantMsg)
}

func TestSearch_InvalidRequests(t *testing.T) {
	tests := []struct {
		name      string
		body      string
		wantField string // "" = no field list, just the message
		wantMsg   string
	}{
		{"empty body", ``, "", "empty"},
		{"not json", `{origin`, "", "invalid JSON"},
		{"two objects", briefRequest + briefRequest, "", "single object"},
		{"array", `[` + briefRequest + `]`, "", "invalid JSON"},
		{"unknown field", `{"origin":"CGK","destination":"DPS","departureDate":"2025-12-15","maxPrise":1}`, "", "unknown field"},
		{"wrong type", `{"origin":"CGK","destination":"DPS","departureDate":"2025-12-15","passengers":"two"}`, "", "invalid JSON"},
		{"missing origin", `{"destination":"DPS","departureDate":"2025-12-15"}`, "origin", "required"},
		{"bad airport code", `{"origin":"CGKK","destination":"DPS","departureDate":"2025-12-15"}`, "origin", "3-letter"},
		{"unknown airport", `{"origin":"CGK","destination":"XYZ","departureDate":"2025-12-15"}`, "destination", "unknown airport"},
		{"same airports", `{"origin":"CGK","destination":"cgk","departureDate":"2025-12-15"}`, "destination", "differ"},
		{"missing date", `{"origin":"CGK","destination":"DPS"}`, "departureDate", "required"},
		{"bad date", `{"origin":"CGK","destination":"DPS","departureDate":"2025-02-30"}`, "departureDate", "YYYY-MM-DD"},
		{"return date set", `{"origin":"CGK","destination":"DPS","departureDate":"2025-12-15","returnDate":"2025-12-20"}`, "returnDate", "search/multi"},
		{"zero passengers", `{"origin":"CGK","destination":"DPS","departureDate":"2025-12-15","passengers":0}`, "passengers", "at least 1"},
		{"unknown cabin", `{"origin":"CGK","destination":"DPS","departureDate":"2025-12-15","cabinClass":"vip"}`, "cabinClass", "unknown"},
		{"unknown sort", `{"origin":"CGK","destination":"DPS","departureDate":"2025-12-15","sort":"cheapest"}`, "sort", "unknown"},
		{"negative price", `{"origin":"CGK","destination":"DPS","departureDate":"2025-12-15","filters":{"minPrice":-1}}`, "filters.minPrice", "negative"},
		{"min above max", `{"origin":"CGK","destination":"DPS","departureDate":"2025-12-15","filters":{"minPrice":2,"maxPrice":1}}`, "filters.maxPrice", "below"},
		{"negative stops", `{"origin":"CGK","destination":"DPS","departureDate":"2025-12-15","filters":{"maxStops":-1}}`, "filters.maxStops", "negative"},
		{"bad clock", `{"origin":"CGK","destination":"DPS","departureDate":"2025-12-15","filters":{"departureTimeFrom":"6:00"}}`, "filters.departureTimeFrom", "HH:MM"},
		{"window backwards", `{"origin":"CGK","destination":"DPS","departureDate":"2025-12-15","filters":{"arrivalTimeFrom":"20:00","arrivalTimeTo":"08:00"}}`, "filters.arrivalTimeTo", "before"},
		{"zero duration", `{"origin":"CGK","destination":"DPS","departureDate":"2025-12-15","filters":{"maxDurationMinutes":0}}`, "filters.maxDurationMinutes", "at least 1"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			checkBadRequest(t, serve(t, &fakeSearcher{}, http.MethodPost, searchPath, tt.body), tt.wantField, tt.wantMsg)
		})
	}
}

func TestSearch_AllFieldErrorsAtOnce(t *testing.T) {
	rec := serve(t, &fakeSearcher{}, http.MethodPost, searchPath, `{"origin":"","destination":"","departureDate":"x","passengers":-1}`)
	if n := len(decode[ErrorBody](t, rec).Error.Fields); n != 4 {
		t.Errorf("got %d field errors, want 4: %s", n, rec.Body)
	}
}

func TestSearch_ErrorStatus(t *testing.T) {
	tests := []struct {
		err        error
		wantStatus int
		wantCode   string
	}{
		{searchservice.ErrAllProvidersFailed, http.StatusServiceUnavailable, "providers_unavailable"},
		{context.DeadlineExceeded, http.StatusGatewayTimeout, "timeout"},
		{context.Canceled, http.StatusGatewayTimeout, "timeout"},
		{errors.New("something odd"), http.StatusInternalServerError, "internal_error"},
	}
	for _, tt := range tests {
		for _, call := range []struct{ path, body string }{
			{searchPath, briefRequest},
			{multiPath, `[` + briefRequest + `]`},
		} {
			t.Run(tt.wantCode+" "+call.path, func(t *testing.T) {
				rec := serve(t, &fakeSearcher{err: tt.err}, http.MethodPost, call.path, call.body)
				body := decode[ErrorBody](t, rec)
				if rec.Code != tt.wantStatus || body.Error.Code != tt.wantCode {
					t.Errorf("status = %d, code = %s; want %d, %s", rec.Code, body.Error.Code, tt.wantStatus, tt.wantCode)
				}
				if strings.Contains(rec.Body.String(), "something odd") {
					t.Error("internal error details must not leak to the client")
				}
			})
		}
	}
}

func TestSearch_WrongMethod(t *testing.T) {
	for _, path := range []string{searchPath, multiPath} {
		if rec := serve(t, &fakeSearcher{}, http.MethodGet, path, ""); rec.Code != http.StatusMethodNotAllowed {
			t.Errorf("%s: status = %d, want 405", path, rec.Code)
		}
	}
}

func TestSearch_PanicBecomes500(t *testing.T) {
	rec := serve(t, panicSearcher{}, http.MethodPost, searchPath, briefRequest)
	body := decode[ErrorBody](t, rec)
	if rec.Code != http.StatusInternalServerError || body.Error.Code != "internal_error" || body.Error.RequestID == "" {
		t.Errorf("status = %d, body = %s", rec.Code, rec.Body)
	}
}

type panicSearcher struct{}

func (panicSearcher) Search(context.Context, model.SearchQuery) (searchservice.Result, error) {
	panic("boom")
}

func (panicSearcher) SearchMulti(context.Context, []model.SearchQuery) ([]searchservice.Result, error) {
	panic("boom")
}

// --- multi ---

func TestSearchMulti_RequestIsAnArrayOfSearches(t *testing.T) {
	s := &fakeSearcher{}
	rec := serve(t, s, http.MethodPost, multiPath, `[
		{"origin":"cgk","destination":"DPS","departureDate":"2025-12-15","passengers":2,"sort":"price_asc"},
		{"origin":"DPS","destination":"UPG","departureDate":"2025-12-18","passengers":2},
		{"origin":"UPG","destination":"CGK","departureDate":"2025-12-18","returnDate":null,"cabinClass":"business"}]`)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body)
	}
	got := s.gotMulti
	if len(got) != 3 {
		t.Fatalf("queries = %d, want 3", len(got))
	}
	want := []struct {
		origin, destination, date string
		passengers                int
		cabin                     model.CabinClass
		sort                      model.SortOption
	}{
		{"CGK", "DPS", "2025-12-15", 2, model.CabinEconomy, model.SortPriceAsc},
		{"DPS", "UPG", "2025-12-18", 2, model.CabinEconomy, model.SortBestValue},
		{"UPG", "CGK", "2025-12-18", 1, model.CabinBusiness, model.SortBestValue}, // each entry keeps its own fields
	}
	for i, w := range want {
		q := got[i]
		if q.Origin != w.origin || q.Destination != w.destination || q.DepartureDate != date(w.date) ||
			q.Passengers != w.passengers || q.CabinClass != w.cabin || q.Sort != w.sort {
			t.Errorf("query %d = %+v, want %+v", i, q, w)
		}
	}
}

func TestSearchMulti_InvalidRequests(t *testing.T) {
	one := `{"origin":"CGK","destination":"DPS","departureDate":"2025-12-15"}`
	tests := []struct {
		name      string
		body      string
		wantField string // "" = no field list, just the message
		wantMsg   string
	}{
		{"empty body", ``, "", "empty"},
		{"object, not array", one, "", "invalid JSON"},
		{"empty array", `[]`, "", "1 to 5"},
		{"six searches", `[` + strings.Repeat(one+",", 5) + one + `]`, "", "1 to 5"},
		{"unknown field", `[{"origin":"CGK","destination":"DPS","departureDate":"2025-12-15","legs":[]}]`, "", "unknown field"},
		{"bad airport in second", `[` + one + `,{"origin":"DPS","destination":"XYZ","departureDate":"2025-12-20"}]`, "[1].destination", "unknown airport"},
		{"missing date in first", `[{"origin":"CGK","destination":"DPS"},` + one + `]`, "[0].departureDate", "required"},
		{"return date set", `[{"origin":"CGK","destination":"DPS","departureDate":"2025-12-15","returnDate":"2025-12-20"}]`, "[0].returnDate", "search/multi"},
		{"filter in second", `[` + one + `,{"origin":"DPS","destination":"CGK","departureDate":"2025-12-20","filters":{"maxStops":-1}}]`, "[1].filters.maxStops", "negative"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			checkBadRequest(t, serve(t, &fakeSearcher{}, http.MethodPost, multiPath, tt.body), tt.wantField, tt.wantMsg)
		})
	}
}

func TestSearchMulti_ResponseIsAnArrayInRequestOrder(t *testing.T) {
	s := &fakeSearcher{multi: []searchservice.Result{
		{Flights: []model.Flight{throughFlight()}, Metadata: searchservice.Metadata{TotalResults: 1}},
		{Metadata: searchservice.Metadata{ProvidersQueried: 4, ProvidersSucceeded: 4}},
	}}
	rec := serve(t, s, http.MethodPost, multiPath, `[
		{"origin":"CGK","destination":"DPS","departureDate":"2025-12-15","passengers":2},
		{"origin":"DPS","destination":"CGK","departureDate":"2025-12-20","passengers":2}]`)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body)
	}
	var got []map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("responses = %d, want 2", len(got))
	}
	wantCriteria := []string{
		`{"origin":"CGK","destination":"DPS","departure_date":"2025-12-15","passengers":2,"cabin_class":"economy"}`,
		`{"origin":"DPS","destination":"CGK","departure_date":"2025-12-20","passengers":2,"cabin_class":"economy"}`,
	}
	for i, w := range wantCriteria {
		var want any
		_ = json.Unmarshal([]byte(w), &want)
		if !jsonEqual(got[i]["search_criteria"], want) {
			t.Errorf("[%d].search_criteria = %v, want %s", i, got[i]["search_criteria"], w)
		}
	}
	if len(got[0]["flights"].([]any)) != 1 {
		t.Errorf("[0].flights = %v, want 1 flight", got[0]["flights"])
	}
	if m := got[1]["metadata"].(map[string]any); m["providers_succeeded"] != 4.0 {
		t.Errorf("[1].metadata = %v", m)
	}
	if arr, ok := got[1]["flights"].([]any); !ok || len(arr) != 0 { // no flights: [] not null
		t.Errorf("[1].flights = %#v, want []", got[1]["flights"])
	}
}

// --- response shape ---

// throughFlight is JT650 from the Lion Air sample: CGK → SUB → DPS, unknown times at SUB.
func throughFlight() model.Flight {
	wib, wita := time.FixedZone("WIB", 7*3600), time.FixedZone("WITA", 8*3600)
	dep := time.Date(2025, 12, 15, 16, 20, 0, 0, wib)
	arr := time.Date(2025, 12, 15, 21, 10, 0, 0, wita)
	layover := 75 * time.Minute
	aircraft := "Boeing 737-800"
	return model.Flight{
		ID: "JT650_Lion Air", Provider: "Lion Air", FlightNumber: "JT650",
		Airline:   model.Airline{Name: "Lion Air", Code: "JT"},
		Departure: model.Endpoint{Airport: "CGK", City: "Jakarta", Time: dep},
		Arrival:   model.Endpoint{Airport: "DPS", City: "Denpasar", Time: arr},
		Duration:  230 * time.Minute, Stops: 1,
		Segments: []model.Segment{
			{FlightNumber: "JT650", Departure: model.SegmentPoint{Airport: "CGK", City: "Jakarta", Time: &dep}, Arrival: model.SegmentPoint{Airport: "SUB", City: "Surabaya"}},
			{FlightNumber: "JT650", Departure: model.SegmentPoint{Airport: "SUB", City: "Surabaya"}, Arrival: model.SegmentPoint{Airport: "DPS", City: "Denpasar", Time: &arr}, Layover: &layover},
		},
		Price: model.Money{Amount: 780000, Currency: "IDR"}, AvailableSeats: 52,
		CabinClass: model.CabinEconomy, Aircraft: &aircraft,
		Baggage: model.Baggage{CarryOn: "7 kg", Checked: "20 kg"},
		Offers:  []model.Offer{{Provider: "Other", Price: model.Money{Amount: 800000, Currency: "IDR"}, AvailableSeats: 3}},
		Score:   77.6789,
	}
}

func TestResponse_JSONShape(t *testing.T) {
	noAircraft := throughFlight()
	noAircraft.Aircraft, noAircraft.Amenities, noAircraft.Offers = nil, nil, nil

	s := &fakeSearcher{res: searchservice.Result{
		Flights: []model.Flight{throughFlight(), noAircraft},
		Metadata: searchservice.Metadata{
			TotalResults: 2, ProvidersQueried: 4, ProvidersSucceeded: 3, ProvidersFailed: 1,
			InvalidFlights: 1, SearchTime: 285 * time.Millisecond, CacheHit: true,
		},
	}}
	rec := serve(t, s, http.MethodPost, searchPath, `{"origin":"CGK","destination":"DPS","departureDate":"2025-12-15","passengers":2}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body)
	}

	// Compare as generic JSON, so the test pins the exact wire format.
	var got map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	wantJSON := `{
	  "search_criteria": {"origin":"CGK","destination":"DPS","departure_date":"2025-12-15","passengers":2,"cabin_class":"economy"},
	  "metadata": {"total_results":2,"providers_queried":4,"providers_succeeded":3,"providers_failed":1,"invalid_flights":1,"search_time_ms":285,"cache_hit":true},
	  "flights": [
	    {
	      "id":"JT650_Lion Air","provider":"Lion Air","airline":{"name":"Lion Air","code":"JT"},"flight_number":"JT650",
	      "departure":{"airport":"CGK","city":"Jakarta","datetime":"2025-12-15T16:20:00+07:00","timestamp":1765790400},
	      "arrival":{"airport":"DPS","city":"Denpasar","datetime":"2025-12-15T21:10:00+08:00","timestamp":1765804200},
	      "duration":{"total_minutes":230,"formatted":"3h 50m"},
	      "stops":1,
	      "segments":[
	        {"flight_number":"JT650",
	         "departure":{"airport":"CGK","city":"Jakarta","datetime":"2025-12-15T16:20:00+07:00","timestamp":1765790400},
	         "arrival":{"airport":"SUB","city":"Surabaya","datetime":null,"timestamp":null}},
	        {"flight_number":"JT650",
	         "departure":{"airport":"SUB","city":"Surabaya","datetime":null,"timestamp":null},
	         "arrival":{"airport":"DPS","city":"Denpasar","datetime":"2025-12-15T21:10:00+08:00","timestamp":1765804200},
	         "layover_minutes":75}
	      ],
	      "price":{"amount":780000,"currency":"IDR","total":1560000,"formatted":"Rp 780.000","total_formatted":"Rp 1.560.000"},
	      "available_seats":52,"cabin_class":"economy","aircraft":"Boeing 737-800","amenities":[],
	      "baggage":{"carry_on":"7 kg","checked":"20 kg"},
	      "offers":[{"provider":"Other","price":{"amount":800000,"currency":"IDR","total":1600000,"formatted":"Rp 800.000","total_formatted":"Rp 1.600.000"},"available_seats":3}],
	      "best_value_score":77.68
	    }
	  ]
	}`
	var want map[string]any
	if err := json.Unmarshal([]byte(wantJSON), &want); err != nil {
		t.Fatal(err)
	}

	if len(got) != 3 {
		t.Errorf("top-level keys = %v, want search_criteria, metadata and flights", got)
	}
	for _, key := range []string{"search_criteria", "metadata"} {
		if !jsonEqual(got[key], want[key]) {
			t.Errorf("%s:\n got  %v\n want %v", key, got[key], want[key])
		}
	}

	gotFlights := got["flights"].([]any)
	if len(gotFlights) != 2 {
		t.Fatalf("flights = %d, want 2", len(gotFlights))
	}
	if !jsonEqual(gotFlights[0], want["flights"].([]any)[0]) {
		g, _ := json.MarshalIndent(gotFlights[0], "", "  ")
		t.Errorf("flight:\n%s", g)
	}

	// Missing optional data: aircraft null, empty arrays (not null).
	second := gotFlights[1].(map[string]any)
	if second["aircraft"] != nil {
		t.Errorf("aircraft = %v, want null", second["aircraft"])
	}
	for _, key := range []string{"amenities", "offers"} {
		if arr, ok := second[key].([]any); !ok || len(arr) != 0 {
			t.Errorf("%s = %#v, want []", key, second[key])
		}
	}
}

func TestResponse_NoFlightsIsEmptyArray(t *testing.T) {
	rec := serve(t, &fakeSearcher{}, http.MethodPost, searchPath, briefRequest)
	var got map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &got)
	if arr, ok := got["flights"].([]any); !ok || len(arr) != 0 {
		t.Errorf("flights = %#v, want []", got["flights"])
	}
}

func jsonEqual(a, b any) bool {
	x, _ := json.Marshal(a)
	y, _ := json.Marshal(b)
	return string(x) == string(y)
}
