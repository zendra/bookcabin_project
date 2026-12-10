package httpclient

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/zendra/bookcabin_project/config"
	"github.com/zendra/bookcabin_project/service/provider"
)

var testReq = provider.SearchRequest{
	Origin: "CGK", Destination: "DPS", DepartureDate: "2025-12-15", Passengers: 1, CabinClass: "economy",
}

// mockCfg is a mock provider with no delay that answers with payload.
func mockCfg(payload string, failRate float64) config.ProviderConfig {
	return config.ProviderConfig{
		Enabled:   true,
		TimeoutMs: 1000,
		UseMock:   true,
		Mock:      config.MockConfig{FailRate: failRate, Payload: payload},
	}
}

func sample(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", "sample_response", name))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestGaruda_DecodesSample(t *testing.T) {
	resp, err := NewGarudaClient(mockCfg(sample(t, "garuda_indonesia_search_response.json"), 0)).
		SearchFlights(context.Background(), testReq)
	if err != nil {
		t.Fatal(err)
	}
	if len(resp.Flights) != 3 {
		t.Fatalf("flights = %d, want 3", len(resp.Flights))
	}
	ga315 := resp.Flights[2]
	if ga315.FlightID != "GA315" || len(ga315.Segments) != 2 {
		t.Fatalf("GA315 = %+v", ga315)
	}
	if ga315.Segments[0].LayoverMinutes != nil || ga315.Segments[1].LayoverMinutes == nil || *ga315.Segments[1].LayoverMinutes != 105 {
		t.Errorf("GA315 layovers = %v, %v", ga315.Segments[0].LayoverMinutes, ga315.Segments[1].LayoverMinutes)
	}
	if ga315.Amenities != nil {
		t.Errorf("GA315 amenities must stay missing (nil), got %v", ga315.Amenities)
	}
	ga400 := resp.Flights[0]
	if ga400.Price.Amount != 1250000 || ga400.Baggage.Checked != 2 || ga400.Aircraft == nil || *ga400.Aircraft != "Boeing 737-800" {
		t.Errorf("GA400 = %+v", ga400)
	}
}

func TestLion_DecodesSample(t *testing.T) {
	resp, err := NewLionClient(mockCfg(sample(t, "lion_air_search_response.json"), 0)).
		SearchFlights(context.Background(), testReq)
	if err != nil {
		t.Fatal(err)
	}
	flights := resp.Data.AvailableFlights
	if len(flights) != 3 {
		t.Fatalf("flights = %d, want 3", len(flights))
	}
	jt740, jt650 := flights[0], flights[2]
	if jt740.StopCount != nil || !jt740.IsDirect {
		t.Errorf("JT740: stop_count must be missing and is_direct true, got %v %v", jt740.StopCount, jt740.IsDirect)
	}
	if jt650.StopCount == nil || *jt650.StopCount != 1 || len(jt650.Layovers) != 1 || jt650.Layovers[0].Airport != "SUB" {
		t.Errorf("JT650 stops = %+v", jt650)
	}
	if jt740.Schedule.DepartureTimezone != "Asia/Jakarta" || jt740.Pricing.FareType != "ECONOMY" {
		t.Errorf("JT740 = %+v", jt740)
	}
}

func TestBatik_DecodesSample(t *testing.T) {
	resp, err := NewBatikClient(mockCfg(sample(t, "batik_air_search_response.json"), 0)).
		SearchFlights(context.Background(), testReq)
	if err != nil {
		t.Fatal(err)
	}
	if len(resp.Results) != 3 {
		t.Fatalf("results = %d, want 3", len(resp.Results))
	}
	id7042 := resp.Results[2]
	if id7042.TravelTime != "3h 5m" || len(id7042.Connections) != 1 || id7042.Connections[0].StopDuration != "55m" {
		t.Errorf("ID7042 = %+v", id7042)
	}
	if id7042.Fare.TotalPrice != 950000 || id7042.Fare.Class != "Y" || id7042.DepartureDateTime != "2025-12-15T18:45:00+0700" {
		t.Errorf("ID7042 fare/time = %+v", id7042)
	}
}

func TestAirAsia_DecodesSample(t *testing.T) {
	resp, err := NewAirAsiaClient(mockCfg(sample(t, "airasia_search_response.json"), 0)).
		SearchFlights(context.Background(), testReq)
	if err != nil {
		t.Fatal(err)
	}
	if len(resp.Flights) != 4 {
		t.Fatalf("flights = %d, want 4", len(resp.Flights))
	}
	qz7250 := resp.Flights[3]
	if qz7250.FlightCode != "QZ7250" || qz7250.DirectFlight || len(qz7250.Stops) != 1 || qz7250.Stops[0].WaitTimeMinutes != 95 {
		t.Errorf("QZ7250 = %+v", qz7250)
	}
	if qz7250.DurationHours != 4.33 || qz7250.PriceIDR != 485000 {
		t.Errorf("QZ7250 duration/price = %v %v", qz7250.DurationHours, qz7250.PriceIDR)
	}
}

func TestEnvelopeErrors(t *testing.T) {
	ctx := context.Background()
	tests := []struct {
		name string
		call func() error
		want string
	}{
		{"garuda status", func() error {
			_, err := NewGarudaClient(mockCfg(`{"status":"error","flights":[]}`, 0)).SearchFlights(ctx, testReq)
			return err
		}, `status "error"`},
		{"lion success false", func() error {
			_, err := NewLionClient(mockCfg(`{"success":false}`, 0)).SearchFlights(ctx, testReq)
			return err
		}, "success is false"},
		{"batik code", func() error {
			_, err := NewBatikClient(mockCfg(`{"code":500,"message":"Internal","results":[]}`, 0)).SearchFlights(ctx, testReq)
			return err
		}, "code 500: Internal"},
		{"airasia status", func() error {
			_, err := NewAirAsiaClient(mockCfg(`{"status":"maintenance"}`, 0)).SearchFlights(ctx, testReq)
			return err
		}, `status "maintenance"`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.call()
			if err == nil || !strings.Contains(err.Error(), "unsuccessful response: "+tt.want) {
				t.Fatalf("want envelope error containing %q, got %v", tt.want, err)
			}
		})
	}
}

func TestProvider_InvalidJSON(t *testing.T) {
	_, err := NewGarudaClient(mockCfg(`{"status":`, 0)).SearchFlights(context.Background(), testReq)
	if err == nil || !strings.Contains(err.Error(), "Garuda Indonesia: decode response") {
		t.Fatalf("want decode error, got %v", err)
	}
}

func TestAirAsia_SimulatedFailure(t *testing.T) {
	_, err := NewAirAsiaClient(mockCfg(sample(t, "airasia_search_response.json"), 1)).
		SearchFlights(context.Background(), testReq)
	if err == nil || !strings.Contains(err.Error(), provider.NameAirAsia+": service temporarily unavailable (simulated)") {
		t.Fatalf("want simulated failure, got %v", err)
	}
}
