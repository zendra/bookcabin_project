package search

import (
	"cmp"
	"slices"

	"github.com/zendra/bookcabin_project/model"
)

// sortFlights sorts flights in place. Ties go to price, then departure, then ID.
func sortFlights(flights []model.Flight, by model.SortOption) {
	slices.SortStableFunc(flights, func(a, b model.Flight) int {
		if c := compareBy(a, b, by); c != 0 {
			return c
		}
		return tieBreak(a, b)
	})
}

// compareBy compares two flights by one sort option only.
func compareBy(a, b model.Flight, by model.SortOption) int {
	switch by {
	case model.SortPriceAsc:
		return cmp.Compare(a.Price.Amount, b.Price.Amount)
	case model.SortPriceDesc:
		return cmp.Compare(b.Price.Amount, a.Price.Amount)
	case model.SortDurationAsc:
		return cmp.Compare(a.Duration, b.Duration)
	case model.SortDurationDesc:
		return cmp.Compare(b.Duration, a.Duration)
	case model.SortDepartureAsc:
		return a.Departure.Time.Compare(b.Departure.Time)
	case model.SortDepartureDesc:
		return b.Departure.Time.Compare(a.Departure.Time)
	case model.SortArrivalAsc:
		return a.Arrival.Time.Compare(b.Arrival.Time)
	case model.SortArrivalDesc:
		return b.Arrival.Time.Compare(a.Arrival.Time)
	default: // best_value: highest score first
		return cmp.Compare(b.Score, a.Score)
	}
}

func tieBreak(a, b model.Flight) int {
	if c := cmp.Compare(a.Price.Amount, b.Price.Amount); c != 0 {
		return c
	}
	if c := a.Departure.Time.Compare(b.Departure.Time); c != 0 {
		return c
	}
	return cmp.Compare(a.ID, b.ID)
}
