package search

import (
	"strings"

	"github.com/zendra/bookcabin_project/model"
)

// matchesSearch reports whether a flight matches the search route, date, cabin and seats.
func matchesSearch(f model.Flight, q model.SearchQuery) bool {
	return f.Departure.Airport == q.Origin &&
		f.Arrival.Airport == q.Destination &&
		q.DepartureDate.Matches(f.Departure.Time) &&
		f.CabinClass == q.CabinClass &&
		f.AvailableSeats >= q.Passengers
}

// matchesFilters reports whether a flight passes the optional filters.
func matchesFilters(f model.Flight, fl model.Filters) bool {
	if fl.MinPrice != nil && f.Price.Amount < *fl.MinPrice {
		return false
	}
	if fl.MaxPrice != nil && f.Price.Amount > *fl.MaxPrice {
		return false
	}
	if fl.MaxStops != nil && f.Stops > *fl.MaxStops {
		return false
	}
	if fl.Departure != nil && !fl.Departure.Contains(f.Departure.Time) {
		return false
	}
	if fl.Arrival != nil && !fl.Arrival.Contains(f.Arrival.Time) {
		return false
	}
	if fl.MaxDuration != nil && f.Duration > *fl.MaxDuration {
		return false
	}
	if len(fl.Airlines) > 0 && !matchesAirline(f.Airline, fl.Airlines) {
		return false
	}
	return true
}

// matchesAirline reports whether the airline is in the list.
func matchesAirline(a model.Airline, airlines []string) bool {
	for _, want := range airlines {
		want = strings.TrimSpace(want)
		if strings.EqualFold(want, a.Code) || strings.EqualFold(want, a.Name) {
			return true
		}
	}
	return false
}

// filterSearch keeps the flights that match the search.
func filterSearch(flights []model.Flight, q model.SearchQuery) []model.Flight {
	kept := make([]model.Flight, 0, len(flights))
	for _, f := range flights {
		if matchesSearch(f, q) {
			kept = append(kept, f)
		}
	}
	return kept
}

// filterRequest keeps the flights that pass the filters.
func filterRequest(flights []model.Flight, fl model.Filters) []model.Flight {
	kept := make([]model.Flight, 0, len(flights))
	for _, f := range flights {
		if matchesFilters(f, fl) {
			kept = append(kept, f)
		}
	}
	return kept
}
