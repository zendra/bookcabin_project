package provider

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/zendra/bookcabin_project/model"
	"github.com/zendra/bookcabin_project/pkg/airport"
	"github.com/zendra/bookcabin_project/pkg/timeutil"
)

// LionClient calls the Lion Air search API.
type LionClient interface {
	SearchFlights(ctx context.Context, req SearchRequest) (*LionSearchResponse, error)
}

// LionAdapter turns Lion Air responses into model.Flight.
type LionAdapter struct {
	client LionClient
	log    *slog.Logger
}

func NewLionAdapter(client LionClient, log *slog.Logger) *LionAdapter {
	return &LionAdapter{client: client, log: log.With("provider", NameLionAir)}
}

// Search calls the API and converts every flight.
func (a *LionAdapter) Search(ctx context.Context, q model.SearchQuery) ([]model.Flight, error) {
	resp, err := a.client.SearchFlights(ctx, toRequest(q))
	if err != nil {
		return nil, err
	}
	flights := make([]model.Flight, 0, len(resp.Data.AvailableFlights))
	for _, raw := range resp.Data.AvailableFlights {
		f, warnings, err := convertLion(raw)
		if keep(a.log, f, warnings, err) {
			flights = append(flights, f)
		}
	}
	return flights, nil
}

func convertLion(raw LionFlight) (model.Flight, []string, error) {
	fail := func(err error) (model.Flight, []string, error) {
		return model.Flight{}, nil, fmt.Errorf("%s: %w", raw.ID, err)
	}
	cabin, err := parseCabin(raw.Pricing.FareType)
	if err != nil {
		return fail(err)
	}
	dep, err := lionTime(raw.Schedule.Departure, raw.Schedule.DepartureTimezone, raw.Route.From.Code)
	if err != nil {
		return fail(fmt.Errorf("departure: %w", err))
	}
	arr, err := lionTime(raw.Schedule.Arrival, raw.Schedule.ArrivalTimezone, raw.Route.To.Code)
	if err != nil {
		return fail(fmt.Errorf("arrival: %w", err))
	}

	list := make([]stop, 0, len(raw.Layovers))
	for _, l := range raw.Layovers {
		list = append(list, stop{Airport: l.Airport, Layover: minutes(l.DurationMinutes)})
	}
	declared := len(list)
	switch {
	case raw.StopCount != nil:
		declared = *raw.StopCount
	case raw.IsDirect:
		declared = 0
	case len(list) == 0:
		return fail(errors.New("is_direct is false but no stops given"))
	}
	stops, warns, err := resolveStops(declared, list)
	if err != nil {
		return fail(err)
	}

	var services []string
	if raw.Services.WifiAvailable {
		services = append(services, "wifi")
	}
	if raw.Services.MealsIncluded {
		services = append(services, "meal")
	}

	f := model.Flight{
		Provider:       NameLionAir,
		Airline:        model.Airline{Name: raw.Carrier.Name, Code: raw.Carrier.IATA},
		FlightNumber:   raw.ID,
		Departure:      endpoint(raw.Route.From.Code, raw.Route.From.City, dep),
		Arrival:        endpoint(raw.Route.To.Code, raw.Route.To.City, arr),
		Price:          price(raw.Pricing.Total, raw.Pricing.Currency),
		AvailableSeats: raw.SeatsLeft,
		CabinClass:     cabin,
		Aircraft:       raw.PlaneType,
		Amenities:      amenities(services),
		Baggage: model.Baggage{
			CarryOn: strings.TrimSpace(raw.Services.BaggageAllowance.Cabin),
			Checked: strings.TrimSpace(raw.Services.BaggageAllowance.Hold),
		},
	}
	f.Segments = throughSegments(raw.ID, f.Departure, f.Arrival, stops)

	warns = append(warns, checkDuration(time.Duration(raw.FlightTime)*time.Minute, f.Departure.Time, f.Arrival.Time)...)
	return finalize(f), warns, nil
}

// lionTime parses Lion Air's local time in its time zone.
func lionTime(value, zone, airportCode string) (time.Time, error) {
	var loc *time.Location
	if zone != "" {
		var err error
		if loc, err = loadZone(zone); err != nil {
			return time.Time{}, err
		}
	} else if l, ok := airport.Location(airportCode); ok {
		loc = l
	} else {
		return time.Time{}, errors.New("no time zone and unknown airport " + airportCode)
	}
	return timeutil.ParseLocalDateTime(value, loc)
}
