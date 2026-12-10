package provider

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/zendra/bookcabin_project/model"
	"github.com/zendra/bookcabin_project/pkg/timeutil"
)

// AirAsiaClient calls the AirAsia search API.
type AirAsiaClient interface {
	SearchFlights(ctx context.Context, req SearchRequest) (*AirAsiaSearchResponse, error)
}

// AirAsiaAdapter turns AirAsia responses into model.Flight.
type AirAsiaAdapter struct {
	client AirAsiaClient
	log    *slog.Logger
}

func NewAirAsiaAdapter(client AirAsiaClient, log *slog.Logger) *AirAsiaAdapter {
	return &AirAsiaAdapter{client: client, log: log.With("provider", NameAirAsia)}
}

// Search calls the API and converts every flight.
func (a *AirAsiaAdapter) Search(ctx context.Context, q model.SearchQuery) ([]model.Flight, error) {
	resp, err := a.client.SearchFlights(ctx, toRequest(q))
	if err != nil {
		return nil, err
	}
	flights := make([]model.Flight, 0, len(resp.Flights))
	for _, raw := range resp.Flights {
		f, warnings, err := convertAirAsia(raw)
		if keep(a.log, f, warnings, err) {
			flights = append(flights, f)
		}
	}
	return flights, nil
}

func convertAirAsia(raw AirAsiaFlight) (model.Flight, []string, error) {
	fail := func(err error) (model.Flight, []string, error) {
		return model.Flight{}, nil, fmt.Errorf("%s: %w", raw.FlightCode, err)
	}
	cabin, err := parseCabin(raw.CabinClass)
	if err != nil {
		return fail(err)
	}
	dep, err := timeutil.ParseDateTime(raw.DepartTime)
	if err != nil {
		return fail(fmt.Errorf("departure: %w", err))
	}
	arr, err := timeutil.ParseDateTime(raw.ArriveTime)
	if err != nil {
		return fail(fmt.Errorf("arrival: %w", err))
	}

	list := make([]stop, 0, len(raw.Stops))
	for _, s := range raw.Stops {
		list = append(list, stop{Airport: s.Airport, Layover: minutes(s.WaitTimeMinutes)})
	}
	declared := 0
	if !raw.DirectFlight {
		if len(list) == 0 {
			return fail(errors.New("direct_flight is false but no stops given"))
		}
		declared = len(list)
	}
	stops, warns, err := resolveStops(declared, list)
	if err != nil {
		return fail(err)
	}

	carryOn, checked := airAsiaBaggage(raw.BaggageNote)
	f := model.Flight{
		Provider:       NameAirAsia,
		Airline:        model.Airline{Name: raw.Airline, Code: airlineCode(raw.FlightCode)},
		FlightNumber:   raw.FlightCode,
		Departure:      endpoint(raw.FromAirport, "", dep),
		Arrival:        endpoint(raw.ToAirport, "", arr),
		Price:          price(raw.PriceIDR, "IDR"),
		AvailableSeats: raw.Seats,
		CabinClass:     cabin,
		Aircraft:       nil, // AirAsia doesn't send it
		Amenities:      []string{},
		Baggage:        model.Baggage{CarryOn: carryOn, Checked: checked},
	}
	f.Segments = throughSegments(raw.FlightCode, f.Departure, f.Arrival, stops)

	warns = append(warns, checkDuration(timeutil.FromHours(raw.DurationHours), f.Departure.Time, f.Arrival.Time)...)
	return finalize(f), warns, nil
}

// airlineCode returns the airline code of a flight number ("QZ7250" → "QZ").
func airlineCode(flightNumber string) string {
	fn := strings.ToUpper(strings.TrimSpace(flightNumber))
	if len(fn) < 3 {
		return ""
	}
	return fn[:2]
}

// airAsiaBaggage splits AirAsia's baggage note into carry-on and checked.
func airAsiaBaggage(note string) (carryOn, checked string) {
	carry, rest, found := strings.Cut(note, ",")
	carryOn = strings.TrimSpace(carry)
	if !found {
		return carryOn, ""
	}
	rest = strings.TrimSpace(rest)
	for _, prefix := range []string{"checked baggage", "checked bags", "checked bag", "checked"} {
		if len(rest) >= len(prefix) && strings.EqualFold(rest[:len(prefix)], prefix) {
			rest = strings.TrimSpace(rest[len(prefix):])
			break
		}
	}
	return carryOn, capitalize(rest)
}

func capitalize(s string) string {
	r, size := utf8.DecodeRuneInString(s)
	if size == 0 {
		return s
	}
	return string(unicode.ToUpper(r)) + s[size:]
}
