package provider

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/zendra/bookcabin_project/model"
)

// loadSample decodes a file from sample_response/ into a wire struct.
func loadSample[T any](t *testing.T, name string) *T {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", "sample_response", name))
	if err != nil {
		t.Fatal(err)
	}
	var v T
	if err := json.Unmarshal(b, &v); err != nil {
		t.Fatal(err)
	}
	return &v
}

// fakeClient implements every provider client interface with a canned answer.
type fakeClient[R any] struct {
	resp    *R
	err     error
	gotReq  SearchRequest
	gotCall bool
}

func (f *fakeClient[R]) SearchFlights(_ context.Context, req SearchRequest) (*R, error) {
	f.gotReq, f.gotCall = req, true
	return f.resp, f.err
}

// testLogger returns a logger that writes to buf, so tests can check warnings.
func testLogger(buf *bytes.Buffer) *slog.Logger {
	return slog.New(slog.NewTextHandler(buf, &slog.HandlerOptions{Level: slog.LevelDebug}))
}

var testQuery = model.SearchQuery{
	Origin:        "CGK",
	Destination:   "DPS",
	DepartureDate: model.Date{Year: 2025, Month: time.December, Day: 15},
	Passengers:    2,
	CabinClass:    model.CabinEconomy,
}

// summary is a readable, comparable view of a converted flight.
type summary struct {
	ID        string
	Airline   string // "Name (Code)"
	Departure string // "CGK Jakarta 2025-12-15T06:00:00+07:00"
	Arrival   string
	Minutes   int
	Stops     int
	Price     string // "1250000 IDR"
	Seats     int
	Cabin     model.CabinClass
	Aircraft  string // "<nil>" when nil
	Amenities []string
	Baggage   string // "carry-on | checked"
	Segments  []string
}

func summarize(f model.Flight) summary {
	aircraft := "<nil>"
	if f.Aircraft != nil {
		aircraft = *f.Aircraft
	}
	segs := make([]string, len(f.Segments))
	for i, s := range f.Segments {
		segs[i] = fmt.Sprintf("%s %s→%s %s→%s layover=%s",
			s.FlightNumber, s.Departure.Airport, s.Arrival.Airport, clock(s.Departure.Time), clock(s.Arrival.Time), mins(s.Layover))
	}
	return summary{
		ID:        f.ID,
		Airline:   fmt.Sprintf("%s (%s)", f.Airline.Name, f.Airline.Code),
		Departure: fmt.Sprintf("%s %s %s", f.Departure.Airport, f.Departure.City, f.Departure.Time.Format(time.RFC3339)),
		Arrival:   fmt.Sprintf("%s %s %s", f.Arrival.Airport, f.Arrival.City, f.Arrival.Time.Format(time.RFC3339)),
		Minutes:   int(f.Duration / time.Minute),
		Stops:     f.Stops,
		Price:     fmt.Sprintf("%d %s", f.Price.Amount, f.Price.Currency),
		Seats:     f.AvailableSeats,
		Cabin:     f.CabinClass,
		Aircraft:  aircraft,
		Amenities: f.Amenities,
		Baggage:   f.Baggage.CarryOn + " | " + f.Baggage.Checked,
		Segments:  segs,
	}
}

func clock(t *time.Time) string {
	if t == nil {
		return "?"
	}
	return t.Format("15:04Z07:00")
}

func mins(d *time.Duration) string {
	if d == nil {
		return "-"
	}
	return fmt.Sprintf("%dm", int(*d/time.Minute))
}

// checkFlights compares converted flights with the expected summaries, in order.
func checkFlights(t *testing.T, got []model.Flight, want []summary) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("got %d flights, want %d", len(got), len(want))
	}
	for i := range want {
		g := summarize(got[i])
		if !reflect.DeepEqual(g, want[i]) {
			t.Errorf("flight %d (%s):\n got  %+v\n want %+v", i, want[i].ID, g, want[i])
		}
		if got[i].Amenities == nil {
			t.Errorf("flight %s: amenities must never be nil", want[i].ID)
		}
	}
}

// warningsOf converts one raw flight and returns its warnings joined.
func warningsOf(t *testing.T, warns []string, err error) string {
	t.Helper()
	if err != nil {
		t.Fatalf("convert: %v", err)
	}
	return strings.Join(warns, "; ")
}
