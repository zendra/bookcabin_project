package provider

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"
)

// ---------- Garuda Indonesia ----------

func TestGaruda_SampleFlights(t *testing.T) {
	client := &fakeClient[GarudaSearchResponse]{resp: loadSample[GarudaSearchResponse](t, "garuda_indonesia_search_response.json")}
	got, err := NewGarudaAdapter(client, testLogger(&bytes.Buffer{})).Search(context.Background(), testQuery)
	if err != nil {
		t.Fatal(err)
	}
	checkFlights(t, got, []summary{
		{
			ID: "GA400_Garuda Indonesia", Airline: "Garuda Indonesia (GA)",
			Departure: "CGK Jakarta 2025-12-15T06:00:00+07:00", Arrival: "DPS Denpasar 2025-12-15T08:50:00+08:00",
			Minutes: 110, Stops: 0, Price: "1250000 IDR", Seats: 28, Cabin: "economy", Aircraft: "Boeing 737-800",
			Amenities: []string{"wifi", "meal", "entertainment"}, Baggage: "1 piece | 2 pieces",
			Segments: []string{"GA400 CGK→DPS 06:00+07:00→08:50+08:00 layover=-"},
		},
		{
			ID: "GA410_Garuda Indonesia", Airline: "Garuda Indonesia (GA)",
			Departure: "CGK Jakarta 2025-12-15T09:30:00+07:00", Arrival: "DPS Denpasar 2025-12-15T12:25:00+08:00",
			Minutes: 115, Stops: 0, Price: "1450000 IDR", Seats: 15, Cabin: "economy", Aircraft: "Airbus A330-300",
			Amenities: []string{"wifi", "power_outlet", "meal", "entertainment"}, Baggage: "1 piece | 2 pieces",
			Segments: []string{"GA410 CGK→DPS 09:30+07:00→12:25+08:00 layover=-"},
		},
		{
			// Segments win over the wrong top level (arrival SUB, stops 0, 90 min).
			ID: "GA315_Garuda Indonesia", Airline: "Garuda Indonesia (GA)",
			Departure: "CGK Jakarta 2025-12-15T14:00:00+07:00", Arrival: "DPS Denpasar 2025-12-15T18:45:00+08:00",
			Minutes: 225, Stops: 1, Price: "1850000 IDR", Seats: 22, Cabin: "economy", Aircraft: "Boeing 737",
			Amenities: []string{}, Baggage: "1 piece | 2 pieces",
			Segments: []string{
				"GA315 CGK→SUB 14:00+07:00→15:30+07:00 layover=-",
				"GA332 SUB→DPS 17:15+07:00→18:45+08:00 layover=105m",
			},
		},
	})
}

func TestGaruda_GA315Warnings(t *testing.T) {
	resp := loadSample[GarudaSearchResponse](t, "garuda_indonesia_search_response.json")
	_, warns, err := convertGaruda(resp.Flights[2])
	w := warningsOf(t, warns, err)
	for _, want := range []string{
		"top-level arrival SUB disagrees with segments (DPS)",
		"top-level stops 0 disagrees with segments (1)",
		"segment durations + layovers (4h 45m) disagree with timestamps (3h 45m)",
		"reported duration 1h 30m disagrees with timestamps (3h 45m)",
	} {
		if !strings.Contains(w, want) {
			t.Errorf("missing warning %q in: %s", want, w)
		}
	}

	// Clean flights produce no warnings.
	if _, warns, _ := convertGaruda(resp.Flights[0]); len(warns) != 0 {
		t.Errorf("GA400 must have no warnings, got %v", warns)
	}
}

func TestGaruda_EdgeCases(t *testing.T) {
	base := loadSample[GarudaSearchResponse](t, "garuda_indonesia_search_response.json").Flights[0]

	// Garuda's segments are the only source of stops; the top-level "stops" is ignored.
	// Without segments, the flight is direct.
	stopsNoSegments := base
	stopsNoSegments.Stops = 1
	f, _, err := convertGaruda(stopsNoSegments)
	if err != nil || f.Stops != 0 || len(f.Segments) != 1 {
		t.Errorf("stops without segments: want a direct flight, got stops = %d, segments = %d, err = %v", f.Stops, len(f.Segments), err)
	}

	badTime := base
	badTime.Departure.Time = "15/12/2025 06:00"
	if _, _, err := convertGaruda(badTime); err == nil || !strings.Contains(err.Error(), "departure") {
		t.Errorf("bad time: want error, got %v", err)
	}

	// A missing layover_minutes is computed from the segment times.
	conn := loadSample[GarudaSearchResponse](t, "garuda_indonesia_search_response.json").Flights[2]
	conn.Segments = append([]GarudaSegment(nil), conn.Segments...)
	conn.Segments[1].LayoverMinutes = nil
	f, _, err = convertGaruda(conn)
	if err != nil {
		t.Fatal(err)
	}
	if got := mins(f.Segments[1].Layover); got != "105m" {
		t.Errorf("computed layover = %s, want 105m", got)
	}
}

// ---------- Lion Air ----------

func TestLion_SampleFlights(t *testing.T) {
	client := &fakeClient[LionSearchResponse]{resp: loadSample[LionSearchResponse](t, "lion_air_search_response.json")}
	got, err := NewLionAdapter(client, testLogger(&bytes.Buffer{})).Search(context.Background(), testQuery)
	if err != nil {
		t.Fatal(err)
	}
	checkFlights(t, got, []summary{
		{
			// Offset-less local times read in their IANA zones.
			ID: "JT740_Lion Air", Airline: "Lion Air (JT)",
			Departure: "CGK Jakarta 2025-12-15T05:30:00+07:00", Arrival: "DPS Denpasar 2025-12-15T08:15:00+08:00",
			Minutes: 105, Stops: 0, Price: "950000 IDR", Seats: 45, Cabin: "economy", Aircraft: "Boeing 737-900ER",
			Amenities: []string{}, Baggage: "7 kg | 20 kg",
			Segments: []string{"JT740 CGK→DPS 05:30+07:00→08:15+08:00 layover=-"},
		},
		{
			ID: "JT742_Lion Air", Airline: "Lion Air (JT)",
			Departure: "CGK Jakarta 2025-12-15T11:45:00+07:00", Arrival: "DPS Denpasar 2025-12-15T14:35:00+08:00",
			Minutes: 110, Stops: 0, Price: "890000 IDR", Seats: 38, Cabin: "economy", Aircraft: "Boeing 737-800",
			Amenities: []string{}, Baggage: "7 kg | 20 kg",
			Segments: []string{"JT742 CGK→DPS 11:45+07:00→14:35+08:00 layover=-"},
		},
		{
			// Through flight: unknown times at SUB, layover on segment 2.
			ID: "JT650_Lion Air", Airline: "Lion Air (JT)",
			Departure: "CGK Jakarta 2025-12-15T16:20:00+07:00", Arrival: "DPS Denpasar 2025-12-15T21:10:00+08:00",
			Minutes: 230, Stops: 1, Price: "780000 IDR", Seats: 52, Cabin: "economy", Aircraft: "Boeing 737-800",
			Amenities: []string{}, Baggage: "7 kg | 20 kg",
			Segments: []string{
				"JT650 CGK→SUB 16:20+07:00→? layover=-",
				"JT650 SUB→DPS ?→21:10+08:00 layover=75m",
			},
		},
	})
}

func TestLion_EdgeCases(t *testing.T) {
	base := loadSample[LionSearchResponse](t, "lion_air_search_response.json").Data.AvailableFlights[0]

	// Amenities from booleans.
	withServices := base
	withServices.Services.WifiAvailable, withServices.Services.MealsIncluded = true, true
	f, _, err := convertLion(withServices)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(f.Amenities, ",") != "wifi,meal" {
		t.Errorf("amenities = %v, want [wifi meal]", f.Amenities)
	}

	// Missing zone name: the airport's zone is used.
	noZone := base
	noZone.Schedule.DepartureTimezone, noZone.Schedule.ArrivalTimezone = "", ""
	if f, _, err = convertLion(noZone); err != nil || f.Duration.Minutes() != 105 {
		t.Errorf("no zone: duration = %v, err = %v; want 105m", f.Duration, err)
	}

	badZone := base
	badZone.Schedule.DepartureTimezone = "Mars/Olympus"
	if _, _, err := convertLion(badZone); err == nil || !strings.Contains(err.Error(), "unknown time zone") {
		t.Errorf("bad zone: want error, got %v", err)
	}

	notDirectNoStops := base
	notDirectNoStops.IsDirect = false
	if _, _, err := convertLion(notDirectNoStops); err == nil {
		t.Error("is_direct false without layovers: want error")
	}

	// stop_count disagrees with the list: the list wins, with a warning.
	mismatch := loadSample[LionSearchResponse](t, "lion_air_search_response.json").Data.AvailableFlights[2]
	two := 2
	mismatch.StopCount = &two
	f, warns, err := convertLion(mismatch)
	if err != nil || f.Stops != 1 || !strings.Contains(strings.Join(warns, ";"), "declared 2 stop(s) but listed 1") {
		t.Errorf("stop_count mismatch: stops = %d, warns = %v, err = %v", f.Stops, warns, err)
	}
}

// ---------- Batik Air ----------

func TestBatik_SampleFlights(t *testing.T) {
	client := &fakeClient[BatikSearchResponse]{resp: loadSample[BatikSearchResponse](t, "batik_air_search_response.json")}
	got, err := NewBatikAdapter(client, testLogger(&bytes.Buffer{})).Search(context.Background(), testQuery)
	if err != nil {
		t.Fatal(err)
	}
	checkFlights(t, got, []summary{
		{
			// "+0700" offset without a colon; cabin from booking code "Y"; city from the airport table.
			ID: "ID6514_Batik Air", Airline: "Batik Air (ID)",
			Departure: "CGK Jakarta 2025-12-15T07:15:00+07:00", Arrival: "DPS Denpasar 2025-12-15T10:00:00+08:00",
			Minutes: 105, Stops: 0, Price: "1100000 IDR", Seats: 32, Cabin: "economy", Aircraft: "Airbus A320",
			Amenities: []string{"snack", "beverage"}, Baggage: "7kg | 20kg",
			Segments: []string{"ID6514 CGK→DPS 07:15+07:00→10:00+08:00 layover=-"},
		},
		{
			ID: "ID6520_Batik Air", Airline: "Batik Air (ID)",
			Departure: "CGK Jakarta 2025-12-15T13:30:00+07:00", Arrival: "DPS Denpasar 2025-12-15T16:20:00+08:00",
			Minutes: 110, Stops: 0, Price: "1180000 IDR", Seats: 18, Cabin: "economy", Aircraft: "Boeing 737-800",
			Amenities: []string{"meal", "beverage", "entertainment"}, Baggage: "7kg | 20kg",
			Segments: []string{"ID6520 CGK→DPS 13:30+07:00→16:20+08:00 layover=-"},
		},
		{
			// travelTime says 3h 5m; the timestamps say 4h 5m, and they win.
			ID: "ID7042_Batik Air", Airline: "Batik Air (ID)",
			Departure: "CGK Jakarta 2025-12-15T18:45:00+07:00", Arrival: "DPS Denpasar 2025-12-15T23:50:00+08:00",
			Minutes: 245, Stops: 1, Price: "950000 IDR", Seats: 41, Cabin: "economy", Aircraft: "Airbus A320",
			Amenities: []string{"snack"}, Baggage: "7kg | 20kg",
			Segments: []string{
				"ID7042 CGK→UPG 18:45+07:00→? layover=-",
				"ID7042 UPG→DPS ?→23:50+08:00 layover=55m",
			},
		},
	})
}

func TestBatik_ID7042DurationWarning(t *testing.T) {
	resp := loadSample[BatikSearchResponse](t, "batik_air_search_response.json")
	_, warns, err := convertBatik(resp.Results[2])
	if w := warningsOf(t, warns, err); !strings.Contains(w, "reported duration 3h 5m disagrees with timestamps (4h 5m)") {
		t.Errorf("warnings = %s", w)
	}
	if _, warns, _ := convertBatik(resp.Results[0]); len(warns) != 0 {
		t.Errorf("ID6514 must have no warnings, got %v", warns)
	}
}

func TestBatik_EdgeCases(t *testing.T) {
	conn := loadSample[BatikSearchResponse](t, "batik_air_search_response.json").Results[2]
	conn.Connections = []BatikConnection{{StopAirport: "UPG", StopDuration: "about an hour"}}
	f, warns, err := convertBatik(conn)
	if err != nil {
		t.Fatal(err)
	}
	if f.Segments[1].Layover != nil || !strings.Contains(strings.Join(warns, ";"), "unreadable stopDuration") {
		t.Errorf("unreadable stopDuration: layover = %v, warns = %v", f.Segments[1].Layover, warns)
	}

	noConn := loadSample[BatikSearchResponse](t, "batik_air_search_response.json").Results[2]
	noConn.Connections = nil
	if _, _, err := convertBatik(noConn); err == nil || !strings.Contains(err.Error(), "no stop airports") {
		t.Errorf("stops without connections: want error, got %v", err)
	}

	unknownCode := loadSample[BatikSearchResponse](t, "batik_air_search_response.json").Results[0]
	unknownCode.Fare.Class = "Q"
	if _, _, err := convertBatik(unknownCode); err == nil || !strings.Contains(err.Error(), "unknown cabin class") {
		t.Errorf("unknown booking code: want error, got %v", err)
	}
}

func TestBatikBaggage(t *testing.T) {
	tests := []struct{ in, carry, checked string }{
		{"7kg cabin, 20kg checked", "7kg", "20kg"},
		{"20kg checked, 7kg cabin", "7kg", "20kg"},
		{"Cabin 7 kg", "7 kg", ""},
		{"Free baggage", "Free baggage", ""},
		{"", "", ""},
	}
	for _, tt := range tests {
		c, k := batikBaggage(tt.in)
		if c != tt.carry || k != tt.checked {
			t.Errorf("batikBaggage(%q) = (%q, %q), want (%q, %q)", tt.in, c, k, tt.carry, tt.checked)
		}
	}
}

// ---------- AirAsia ----------

func TestAirAsia_SampleFlights(t *testing.T) {
	client := &fakeClient[AirAsiaSearchResponse]{resp: loadSample[AirAsiaSearchResponse](t, "airasia_search_response.json")}
	got, err := NewAirAsiaAdapter(client, testLogger(&bytes.Buffer{})).Search(context.Background(), testQuery)
	if err != nil {
		t.Fatal(err)
	}
	direct := func(id, dep, arr string, minutes int, price string, seats int, seg string) summary {
		return summary{
			ID: id + "_AirAsia", Airline: "AirAsia (QZ)",
			Departure: "CGK Jakarta " + dep, Arrival: "DPS Denpasar " + arr,
			Minutes: minutes, Stops: 0, Price: price, Seats: seats, Cabin: "economy", Aircraft: "<nil>",
			Amenities: []string{}, Baggage: "Cabin baggage only | Additional fee",
			Segments: []string{seg},
		}
	}
	checkFlights(t, got, []summary{
		direct("QZ520", "2025-12-15T04:45:00+07:00", "2025-12-15T07:25:00+08:00", 100, "650000 IDR", 67, "QZ520 CGK→DPS 04:45+07:00→07:25+08:00 layover=-"),
		direct("QZ524", "2025-12-15T10:00:00+07:00", "2025-12-15T12:45:00+08:00", 105, "720000 IDR", 54, "QZ524 CGK→DPS 10:00+07:00→12:45+08:00 layover=-"),
		direct("QZ532", "2025-12-15T19:30:00+07:00", "2025-12-15T22:10:00+08:00", 100, "595000 IDR", 72, "QZ532 CGK→DPS 19:30+07:00→22:10+08:00 layover=-"),
		{
			ID: "QZ7250_AirAsia", Airline: "AirAsia (QZ)",
			Departure: "CGK Jakarta 2025-12-15T15:15:00+07:00", Arrival: "DPS Denpasar 2025-12-15T20:35:00+08:00",
			Minutes: 260, Stops: 1, Price: "485000 IDR", Seats: 88, Cabin: "economy", Aircraft: "<nil>",
			Amenities: []string{}, Baggage: "Cabin baggage only | Additional fee",
			Segments: []string{
				"QZ7250 CGK→SOC 15:15+07:00→? layover=-",
				"QZ7250 SOC→DPS ?→20:35+08:00 layover=95m",
			},
		},
	})
}

// QZ7250 is the flight shown in expected_result.json: every field must match
// (except "timestamp", which is wrong in the sample).
func TestAirAsia_MatchesExpectedResult(t *testing.T) {
	resp := loadSample[AirAsiaSearchResponse](t, "airasia_search_response.json")
	f, _, err := convertAirAsia(resp.Flights[3])
	if err != nil {
		t.Fatal(err)
	}
	checks := []struct {
		field     string
		got, want any
	}{
		{"id", f.ID, "QZ7250_AirAsia"},
		{"provider", f.Provider, "AirAsia"},
		{"airline.name", f.Airline.Name, "AirAsia"},
		{"airline.code", f.Airline.Code, "QZ"},
		{"flight_number", f.FlightNumber, "QZ7250"},
		{"departure.airport", f.Departure.Airport, "CGK"},
		{"departure.city", f.Departure.City, "Jakarta"},
		{"departure.datetime", f.Departure.Time.Format("2006-01-02T15:04:05Z07:00"), "2025-12-15T15:15:00+07:00"},
		{"arrival.airport", f.Arrival.Airport, "DPS"},
		{"arrival.city", f.Arrival.City, "Denpasar"},
		{"arrival.datetime", f.Arrival.Time.Format("2006-01-02T15:04:05Z07:00"), "2025-12-15T20:35:00+08:00"},
		{"duration.total_minutes", int(f.Duration.Minutes()), 260},
		{"stops", f.Stops, 1},
		{"price.amount", f.Price.Amount, int64(485000)},
		{"price.currency", f.Price.Currency, "IDR"},
		{"available_seats", f.AvailableSeats, 88},
		{"cabin_class", string(f.CabinClass), "economy"},
		{"aircraft", f.Aircraft == nil, true},
		{"amenities", len(f.Amenities), 0},
		{"baggage.carry_on", f.Baggage.CarryOn, "Cabin baggage only"},
		{"baggage.checked", f.Baggage.Checked, "Additional fee"},
	}
	for _, c := range checks {
		if c.got != c.want {
			t.Errorf("%s = %v, want %v", c.field, c.got, c.want)
		}
	}
}

func TestAirAsia_EdgeCases(t *testing.T) {
	base := loadSample[AirAsiaSearchResponse](t, "airasia_search_response.json").Flights[0]

	notDirectNoStops := base
	notDirectNoStops.DirectFlight = false
	if _, _, err := convertAirAsia(notDirectNoStops); err == nil {
		t.Error("direct_flight false without stops: want error")
	}

	// direct_flight true but a stop is listed: the list wins, with a warning.
	directWithStop := base
	directWithStop.Stops = []AirAsiaStop{{Airport: "SOC", WaitTimeMinutes: 30}}
	f, warns, err := convertAirAsia(directWithStop)
	if err != nil || f.Stops != 1 || len(warns) == 0 {
		t.Errorf("direct with stop: stops = %d, warns = %v, err = %v", f.Stops, warns, err)
	}

	// No warning for AirAsia's lossy hours (1.67h = 100.2 min vs 100 min).
	if _, warns, _ := convertAirAsia(base); len(warns) != 0 {
		t.Errorf("QZ520 must have no warnings, got %v", warns)
	}
}

func TestAirAsiaBaggage(t *testing.T) {
	tests := []struct{ in, carry, checked string }{
		{"Cabin baggage only, checked bags additional fee", "Cabin baggage only", "Additional fee"},
		{"7kg cabin, Checked baggage 20kg", "7kg cabin", "20kg"},
		{"Cabin baggage only", "Cabin baggage only", ""},
		{"", "", ""},
	}
	for _, tt := range tests {
		c, k := airAsiaBaggage(tt.in)
		if c != tt.carry || k != tt.checked {
			t.Errorf("airAsiaBaggage(%q) = (%q, %q), want (%q, %q)", tt.in, c, k, tt.carry, tt.checked)
		}
	}
}

func TestAirlineCode(t *testing.T) {
	for in, want := range map[string]string{"QZ7250": "QZ", "qz520": "QZ", "6E123": "6E", "QZ": "", "": ""} {
		if got := airlineCode(in); got != want {
			t.Errorf("airlineCode(%q) = %q, want %q", in, got, want)
		}
	}
}

// ---------- Shared behavior ----------

func TestSearch_SendsRequestAndPassesClientErrorThrough(t *testing.T) {
	sentinel := errors.New("503")
	client := &fakeClient[AirAsiaSearchResponse]{err: sentinel}
	_, err := NewAirAsiaAdapter(client, testLogger(&bytes.Buffer{})).Search(context.Background(), testQuery)
	if !errors.Is(err, sentinel) {
		t.Errorf("client error must be returned unchanged, got %v", err)
	}
	want := SearchRequest{Origin: "CGK", Destination: "DPS", DepartureDate: "2025-12-15", Passengers: 2, CabinClass: "economy"}
	if client.gotReq != want {
		t.Errorf("request = %+v, want %+v", client.gotReq, want)
	}
}

func TestSearch_DropsUnbuildableFlightAndLogs(t *testing.T) {
	resp := loadSample[BatikSearchResponse](t, "batik_air_search_response.json")
	resp.Results[1].DepartureDateTime = "not a time"
	var logs bytes.Buffer
	got, err := NewBatikAdapter(&fakeClient[BatikSearchResponse]{resp: resp}, testLogger(&logs)).Search(context.Background(), testQuery)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].FlightNumber != "ID6514" || got[1].FlightNumber != "ID7042" {
		t.Errorf("want ID6514 and ID7042 kept, got %d flights", len(got))
	}
	out := logs.String()
	// The logger carries the provider name; the error names the flight.
	if !strings.Contains(out, "provider flight dropped") || !strings.Contains(out, `provider="Batik Air"`) || !strings.Contains(out, `error="ID6520: departure:`) {
		t.Errorf("drop must be logged with provider and flight, got: %s", out)
	}
	if !strings.Contains(out, "provider data corrected") || !strings.Contains(out, "flight=ID7042") {
		t.Errorf("ID7042 duration correction must be logged, got: %s", out)
	}
}

func TestParseCabin(t *testing.T) {
	tests := []struct {
		in   string
		want string
	}{
		{"economy", "economy"}, {"ECONOMY", "economy"}, {"Y", "economy"}, {"y", "economy"},
		{"W", "premium_economy"}, {"C", "business"}, {"J", "business"}, {"F", "first"},
	}
	for _, tt := range tests {
		got, err := parseCabin(tt.in)
		if err != nil || string(got) != tt.want {
			t.Errorf("parseCabin(%q) = %q, %v; want %q", tt.in, got, err, tt.want)
		}
	}
	if _, err := parseCabin("Z"); err == nil {
		t.Error("unknown code must fail")
	}
}

func TestEndpoint_UnknownAirportPassesThrough(t *testing.T) {
	resp := loadSample[AirAsiaSearchResponse](t, "airasia_search_response.json")
	raw := resp.Flights[0]
	raw.ToAirport = "XXX"
	f, _, err := convertAirAsia(raw)
	if err != nil {
		t.Fatalf("unknown airport must not drop the flight here (validation does): %v", err)
	}
	if f.Arrival.Airport != "XXX" || f.Arrival.City != "" {
		t.Errorf("arrival = %+v", f.Arrival)
	}
}

func TestPrice(t *testing.T) {
	if p := price(1250000.4, ""); p.Amount != 1250000 || p.Currency != "IDR" {
		t.Errorf("price = %+v", p)
	}
	if p := price(999.5, "idr"); p.Amount != 1000 || p.Currency != "IDR" {
		t.Errorf("price = %+v", p)
	}
}
