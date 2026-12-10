package provider

import (
	"context"
	"fmt"
	"log/slog"
	"strings"

	"github.com/zendra/bookcabin_project/model"
	"github.com/zendra/bookcabin_project/pkg/timeutil"
)

// BatikClient calls the Batik Air search API.
type BatikClient interface {
	SearchFlights(ctx context.Context, req SearchRequest) (*BatikSearchResponse, error)
}

// BatikAdapter turns Batik Air responses into model.Flight.
type BatikAdapter struct {
	client BatikClient
	log    *slog.Logger
}

func NewBatikAdapter(client BatikClient, log *slog.Logger) *BatikAdapter {
	return &BatikAdapter{client: client, log: log.With("provider", NameBatikAir)}
}

// Search calls the API and converts every flight.
func (a *BatikAdapter) Search(ctx context.Context, q model.SearchQuery) ([]model.Flight, error) {
	resp, err := a.client.SearchFlights(ctx, toRequest(q))
	if err != nil {
		return nil, err
	}
	flights := make([]model.Flight, 0, len(resp.Results))
	for _, raw := range resp.Results {
		f, warnings, err := convertBatik(raw)
		if keep(a.log, f, warnings, err) {
			flights = append(flights, f)
		}
	}
	return flights, nil
}

func convertBatik(raw BatikFlight) (model.Flight, []string, error) {
	fail := func(err error) (model.Flight, []string, error) {
		return model.Flight{}, nil, fmt.Errorf("%s: %w", raw.FlightNumber, err)
	}
	cabin, err := parseCabin(raw.Fare.Class)
	if err != nil {
		return fail(err)
	}
	dep, err := timeutil.ParseDateTime(raw.DepartureDateTime)
	if err != nil {
		return fail(fmt.Errorf("departure: %w", err))
	}
	arr, err := timeutil.ParseDateTime(raw.ArrivalDateTime)
	if err != nil {
		return fail(fmt.Errorf("arrival: %w", err))
	}

	var warns []string
	list := make([]stop, 0, len(raw.Connections))
	for _, c := range raw.Connections {
		s := stop{Airport: c.StopAirport}
		if d, err := timeutil.ParseHumanDuration(c.StopDuration); err == nil {
			s.Layover = &d
		} else {
			warns = append(warns, fmt.Sprintf("unreadable stopDuration at %s: %v; layover unknown", c.StopAirport, err))
		}
		list = append(list, s)
	}
	stops, w, err := resolveStops(raw.NumberOfStops, list)
	if err != nil {
		return fail(err)
	}
	warns = append(warns, w...)

	carryOn, checked := batikBaggage(raw.BaggageInfo)
	f := model.Flight{
		Provider:       NameBatikAir,
		Airline:        model.Airline{Name: raw.AirlineName, Code: raw.AirlineIATA},
		FlightNumber:   raw.FlightNumber,
		Departure:      endpoint(raw.Origin, "", dep),
		Arrival:        endpoint(raw.Destination, "", arr),
		Price:          price(raw.Fare.TotalPrice, raw.Fare.CurrencyCode),
		AvailableSeats: raw.SeatsAvailable,
		CabinClass:     cabin,
		Aircraft:       raw.AircraftModel,
		Amenities:      amenities(raw.OnboardServices),
		Baggage:        model.Baggage{CarryOn: carryOn, Checked: checked},
	}
	f.Segments = throughSegments(raw.FlightNumber, f.Departure, f.Arrival, stops)

	if d, err := timeutil.ParseHumanDuration(raw.TravelTime); err == nil {
		warns = append(warns, checkDuration(d, f.Departure.Time, f.Arrival.Time)...)
	} else {
		warns = append(warns, fmt.Sprintf("unreadable travelTime: %v; using timestamps", err))
	}
	return finalize(f), warns, nil
}

// batikBaggage splits Batik's baggage text into carry-on and checked.
func batikBaggage(info string) (carryOn, checked string) {
	for _, part := range strings.Split(info, ",") {
		words := strings.Fields(part)
		for i, w := range words {
			switch strings.ToLower(w) {
			case "cabin":
				carryOn = strings.Join(append(words[:i:i], words[i+1:]...), " ")
			case "checked":
				checked = strings.Join(append(words[:i:i], words[i+1:]...), " ")
			}
		}
	}
	if carryOn == "" && checked == "" {
		carryOn = strings.TrimSpace(info)
	}
	return carryOn, checked
}
