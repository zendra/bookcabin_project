package search

import (
	"sort"

	"github.com/zendra/bookcabin_project/model"
)

// dedup merges the same flight from several providers into one, keeping the cheapest.
func dedup(flights []model.Flight) []model.Flight {
	result := make([]model.Flight, 0, len(flights))
	index := make(map[string]int, len(flights)) // key → position in result

	for _, f := range flights {
		key := flightKey(f)
		i, seen := index[key]
		if !seen {
			index[key] = len(result)
			result = append(result, f)
			continue
		}

		main := result[i]
		if f.Price.Amount < main.Price.Amount {
			// the new one is cheaper, so it becomes the main result
			f.Offers = append(main.Offers, offerOf(main))
			result[i] = f
		} else {
			result[i].Offers = append(main.Offers, offerOf(f))
		}
	}

	for i := range result {
		offers := result[i].Offers
		sort.SliceStable(offers, func(a, b int) bool { return offers[a].Price.Amount < offers[b].Price.Amount })
	}
	return result
}

// flightKey identifies a physical flight, whoever sells it.
func flightKey(f model.Flight) string {
	return f.Airline.Code + "|" + f.FlightNumber + "|" + f.Departure.Time.UTC().Format("2006-01-02T15:04")
}

func offerOf(f model.Flight) model.Offer {
	return model.Offer{Provider: f.Provider, Price: f.Price, AvailableSeats: f.AvailableSeats}
}
