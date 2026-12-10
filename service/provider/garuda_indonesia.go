package provider

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/zendra/bookcabin_project/model"
	"github.com/zendra/bookcabin_project/pkg/timeutil"
)

// GarudaClient calls the Garuda Indonesia search API.
type GarudaClient interface {
	SearchFlights(ctx context.Context, req SearchRequest) (*GarudaSearchResponse, error)
}

// GarudaAdapter turns Garuda Indonesia responses into model.Flight.
type GarudaAdapter struct {
	client GarudaClient
	log    *slog.Logger
}

func NewGarudaAdapter(client GarudaClient, log *slog.Logger) *GarudaAdapter {
	return &GarudaAdapter{client: client, log: log.With("provider", NameGarudaIndonesia)}
}

// Search calls the API and converts every flight.
func (a *GarudaAdapter) Search(ctx context.Context, q model.SearchQuery) ([]model.Flight, error) {
	resp, err := a.client.SearchFlights(ctx, toRequest(q))
	if err != nil {
		return nil, err
	}
	flights := make([]model.Flight, 0, len(resp.Flights))
	for _, raw := range resp.Flights {
		f, warnings, err := convertGaruda(raw)
		if keep(a.log, f, warnings, err) {
			flights = append(flights, f)
		}
	}
	return flights, nil
}

func convertGaruda(raw GarudaFlight) (model.Flight, []string, error) {
	fail := func(err error) (model.Flight, []string, error) {
		return model.Flight{}, nil, fmt.Errorf("%s: %w", raw.FlightID, err)
	}
	cabin, err := parseCabin(raw.FareClass)
	if err != nil {
		return fail(err)
	}
	f := model.Flight{
		Provider:       NameGarudaIndonesia,
		Airline:        model.Airline{Name: raw.Airline, Code: raw.AirlineCode},
		FlightNumber:   raw.FlightID,
		Price:          price(raw.Price.Amount, raw.Price.Currency),
		AvailableSeats: raw.AvailableSeats,
		CabinClass:     cabin,
		Aircraft:       raw.Aircraft,
		Amenities:      amenities(raw.Amenities),
		Baggage:        model.Baggage{CarryOn: pieces(raw.Baggage.CarryOn), Checked: pieces(raw.Baggage.Checked)},
	}

	var warns []string
	if len(raw.Segments) > 0 {
		segs, w, err := garudaSegments(raw)
		if err != nil {
			return fail(err)
		}
		warns = append(warns, w...)
		first, last := segs[0], segs[len(segs)-1]
		f.Segments = segs
		f.Departure = model.Endpoint{Airport: first.Departure.Airport, City: first.Departure.City, Time: *first.Departure.Time}
		f.Arrival = model.Endpoint{Airport: last.Arrival.Airport, City: last.Arrival.City, Time: *last.Arrival.Time}
		if raw.Arrival.Airport != f.Arrival.Airport {
			warns = append(warns, fmt.Sprintf("top-level arrival %s disagrees with segments (%s); using segments", raw.Arrival.Airport, f.Arrival.Airport))
		}
		if raw.Stops != len(segs)-1 {
			warns = append(warns, fmt.Sprintf("top-level stops %d disagrees with segments (%d); using segments", raw.Stops, len(segs)-1))
		}
	} else {
		dep, err := timeutil.ParseDateTime(raw.Departure.Time)
		if err != nil {
			return fail(fmt.Errorf("departure: %w", err))
		}
		arr, err := timeutil.ParseDateTime(raw.Arrival.Time)
		if err != nil {
			return fail(fmt.Errorf("arrival: %w", err))
		}
		f.Departure = endpoint(raw.Departure.Airport, raw.Departure.City, dep)
		f.Arrival = endpoint(raw.Arrival.Airport, raw.Arrival.City, arr)
		f.Segments = throughSegments(raw.FlightID, f.Departure, f.Arrival, nil)
	}

	warns = append(warns, checkDuration(time.Duration(raw.DurationMinutes)*time.Minute, f.Departure.Time, f.Arrival.Time)...)
	return finalize(f), warns, nil
}

// garudaSegments converts Garuda's segments.
func garudaSegments(raw GarudaFlight) ([]model.Segment, []string, error) {
	// the provider's city only applies to its own airport
	city := func(code string) string {
		switch code {
		case raw.Departure.Airport:
			return raw.Departure.City
		case raw.Arrival.Airport:
			return raw.Arrival.City
		}
		return ""
	}

	segs := make([]model.Segment, 0, len(raw.Segments))
	var reported time.Duration // segment durations plus layovers, as reported
	for i, s := range raw.Segments {
		dep, err := timeutil.ParseDateTime(s.Departure.Time)
		if err != nil {
			return nil, nil, fmt.Errorf("segment %d departure: %w", i+1, err)
		}
		arr, err := timeutil.ParseDateTime(s.Arrival.Time)
		if err != nil {
			return nil, nil, fmt.Errorf("segment %d arrival: %w", i+1, err)
		}
		seg := model.Segment{
			FlightNumber: s.FlightNumber,
			Departure:    point(s.Departure.Airport, city(s.Departure.Airport), &dep),
			Arrival:      point(s.Arrival.Airport, city(s.Arrival.Airport), &arr),
		}
		if i > 0 {
			if s.LayoverMinutes != nil {
				seg.Layover = minutes(*s.LayoverMinutes)
			} else {
				timeDur := dep.Sub(*segs[i-1].Arrival.Time)
				seg.Layover = &timeDur
			}
			reported += *seg.Layover
		}
		reported += time.Duration(s.DurationMinutes) * time.Minute
		segs = append(segs, seg)
	}

	var warns []string
	start, end := *segs[0].Departure.Time, *segs[len(segs)-1].Arrival.Time
	if actual := end.Sub(start); reported-actual > durationTolerance || actual-reported > durationTolerance {
		warns = append(warns, fmt.Sprintf("segment durations + layovers (%s) disagree with timestamps (%s); using timestamps",
			timeutil.FormatDuration(reported), timeutil.FormatDuration(actual)))
	}
	return segs, warns, nil
}

// pieces formats a piece count, e.g. "2 pieces".
func pieces(n int) string {
	if n == 1 {
		return "1 piece"
	}
	return fmt.Sprintf("%d pieces", n)
}
