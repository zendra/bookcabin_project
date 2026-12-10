package main

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/alicebob/miniredis/v2"

	"github.com/zendra/bookcabin_project/config"
)

// End-to-end: the real config, real wiring, mock provider payloads from config.yaml.

type e2eResponse struct {
	SearchCriteria struct {
		Origin        string `json:"origin"`
		Destination   string `json:"destination"`
		DepartureDate string `json:"departure_date"`
	} `json:"search_criteria"`
	Metadata struct {
		TotalResults       int  `json:"total_results"`
		ProvidersSucceeded int  `json:"providers_succeeded"`
		ProvidersFailed    int  `json:"providers_failed"`
		InvalidFlights     int  `json:"invalid_flights"`
		CacheHit           bool `json:"cache_hit"`
	} `json:"metadata"`
	Flights []struct {
		ID    string `json:"id"`
		Price struct {
			Amount int64 `json:"amount"`
			Total  int64 `json:"total"`
		} `json:"price"`
		Stops int `json:"stops"`
	} `json:"flights"`
}

// flightIDs lists the flight IDs in response order.
func (r e2eResponse) flightIDs() string {
	var ids []string
	for _, f := range r.Flights {
		ids = append(ids, f.ID)
	}
	return strings.Join(ids, ",")
}

// testConfig loads config.yaml without AirAsia's random failures, so results are stable.
func testConfig(t *testing.T) *config.Config {
	t.Helper()
	cfg, err := config.Load("config/config.yaml")
	if err != nil {
		t.Fatal(err)
	}
	cfg.Providers.AirAsia.Mock.FailRate = 0
	return cfg
}

// post sends body to path, checks for 200 and decodes the response into out.
func post(t *testing.T, srv *httptest.Server, path, body string, out any) {
	t.Helper()
	resp, err := http.Post(srv.URL+path, "application/json", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(resp.Body)
		t.Fatalf("status = %d: %s", resp.StatusCode, b)
	}
	if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
		t.Fatal(err)
	}
}

// postSearch sends one search to /search.
func postSearch(t *testing.T, srv *httptest.Server, body string) e2eResponse {
	t.Helper()
	var out e2eResponse
	post(t, srv, "/api/v1/flights/search", body, &out)
	return out
}

// postMulti sends several searches to /search/multi and checks it got wantLen answers.
func postMulti(t *testing.T, srv *httptest.Server, body string, wantLen int) []e2eResponse {
	t.Helper()
	var out []e2eResponse
	post(t, srv, "/api/v1/flights/search/multi", body, &out)
	if len(out) != wantLen {
		t.Fatalf("responses = %d, want %d", len(out), wantLen)
	}
	return out
}

func newTestServer(t *testing.T, cfg *config.Config) *httptest.Server {
	t.Helper()
	h, cleanup := buildHandler(cfg, slog.New(slog.NewTextHandler(io.Discard, nil)))
	srv := httptest.NewServer(h)
	t.Cleanup(func() { srv.Close(); cleanup() })
	return srv
}

const briefRequest = `{"origin":"CGK","destination":"DPS","departureDate":"2025-12-15","returnDate":null,"passengers":1,"cabinClass":"economy"}`

func TestE2E_BriefRequestReturnsAllSampleFlights(t *testing.T) {
	got := postSearch(t, newTestServer(t, testConfig(t)), briefRequest)

	m := got.Metadata
	if m.TotalResults != 13 || len(got.Flights) != 13 || m.ProvidersSucceeded != 4 || m.ProvidersFailed != 0 || m.InvalidFlights != 0 {
		t.Errorf("metadata = %+v, flights = %d; want all 13 sample flights from 4 providers", m, len(got.Flights))
	}
	if c := got.SearchCriteria; c.Origin != "CGK" || c.Destination != "DPS" || c.DepartureDate != "2025-12-15" {
		t.Errorf("search_criteria = %+v", c)
	}
	if m.CacheHit {
		t.Error("no Redis configured: cache_hit must be false")
	}
}

func TestE2E_FiltersSortAndPassengers(t *testing.T) {
	got := postSearch(t, newTestServer(t, testConfig(t)), `{"origin":"CGK","destination":"DPS","departureDate":"2025-12-15",
		"passengers":2,"filters":{"maxPrice":1000000,"maxStops":0},"sort":"price_asc"}`)

	for i, f := range got.Flights {
		if f.Price.Amount > 1000000 || f.Stops != 0 || f.Price.Total != 2*f.Price.Amount {
			t.Errorf("flight %s breaks the filters: %+v", f.ID, f)
		}
		if i > 0 && f.Price.Amount < got.Flights[i-1].Price.Amount {
			t.Errorf("not sorted by price at %s", f.ID)
		}
	}
	// Direct flights ≤ 1.000.000 in the samples: QZ532 595k, QZ520 650k, QZ524 720k, JT742 890k, JT740 950k.
	if ids := got.flightIDs(); ids != "QZ532_AirAsia,QZ520_AirAsia,QZ524_AirAsia,JT742_Lion Air,JT740_Lion Air" {
		t.Errorf("flights = %v", ids)
	}
}

func TestE2E_MultiOneTripMatchesSearch(t *testing.T) {
	srv := newTestServer(t, testConfig(t))
	single := postSearch(t, srv, briefRequest)
	multi := postMulti(t, srv, `[`+briefRequest+`]`, 1)[0]
	if multi.flightIDs() != single.flightIDs() {
		t.Errorf("multi flights = %v\nsearch flights = %v", multi.flightIDs(), single.flightIDs())
	}
}

func TestE2E_MultiRoundTrip(t *testing.T) {
	got := postMulti(t, newTestServer(t, testConfig(t)), `[
		{"origin":"CGK","destination":"DPS","departureDate":"2025-12-15","sort":"price_asc"},
		{"origin":"DPS","destination":"CGK","departureDate":"2025-12-20","sort":"price_asc"}]`, 2)

	if len(got[0].Flights) != 13 {
		t.Errorf("outbound = %d flights, want the 13 sample flights", len(got[0].Flights))
	}
	// The DPS → CGK flights added to config.yaml for 2025-12-20, cheapest first.
	want := "QZ7251_AirAsia,QZ533_AirAsia,QZ521_AirAsia,JT743_Lion Air,JT741_Lion Air,ID6515_Batik Air,GA401_Garuda Indonesia,GA411_Garuda Indonesia"
	if ids := got[1].flightIDs(); ids != want {
		t.Errorf("return flights = %v", ids)
	}
}

func TestE2E_MultiCity(t *testing.T) {
	got := postMulti(t, newTestServer(t, testConfig(t)), `[
		{"origin":"CGK","destination":"DPS","departureDate":"2025-12-15","sort":"price_asc"},
		{"origin":"DPS","destination":"UPG","departureDate":"2025-12-18","sort":"price_asc"},
		{"origin":"UPG","destination":"CGK","departureDate":"2025-12-22","sort":"price_asc"}]`, 3)

	if len(got[0].Flights) != 13 {
		t.Errorf("search 1 = %d flights, want the 13 sample flights", len(got[0].Flights))
	}
	// The flights added to config.yaml for the other two searches, cheapest first.
	want := []string{
		"",
		"JT980_Lion Air,ID6200_Batik Air,GA620_Garuda Indonesia",
		"QZ7703_AirAsia,JT711_Lion Air,GA613_Garuda Indonesia",
	}
	for i := 1; i < 3; i++ {
		if ids := got[i].flightIDs(); ids != want[i] {
			t.Errorf("search %d flights = %v, want %v", i+1, ids, want[i])
		}
	}
	if c := got[2].SearchCriteria; c.Origin != "UPG" || c.Destination != "CGK" || c.DepartureDate != "2025-12-22" {
		t.Errorf("search 3 criteria = %+v", c)
	}
}

func TestE2E_SecondSearchHitsRedis(t *testing.T) {
	cfg := testConfig(t)
	cfg.Cache.Redis.Addr = miniredis.RunT(t).Addr()
	cfg.Cache.Redis.TimeoutMs = 100
	srv := newTestServer(t, cfg)

	first := postSearch(t, srv, briefRequest)
	second := postSearch(t, srv, briefRequest)
	if first.Metadata.CacheHit || !second.Metadata.CacheHit {
		t.Errorf("cache_hit first = %v, second = %v; want false then true", first.Metadata.CacheHit, second.Metadata.CacheHit)
	}
	if len(second.Flights) != 13 {
		t.Errorf("cached search returned %d flights, want 13", len(second.Flights))
	}
}
