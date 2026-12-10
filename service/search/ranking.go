package search

import (
	"github.com/zendra/bookcabin_project/model"
)

// RankingWeights are the best-value score weights. They should add up to 1.
type RankingWeights struct {
	Price    float64 // lowest price is best
	Duration float64 // shortest total duration (layovers included) is best
	Stops    float64 // fewest stops is best
}

// rank sets the best-value score (0–100) of every flight.
func rank(flights []model.Flight, w RankingWeights) {
	if len(flights) == 0 {
		return
	}

	minPrice, maxPrice := flights[0].Price.Amount, flights[0].Price.Amount
	minDur, maxDur := flights[0].Duration, flights[0].Duration
	minStops, maxStops := flights[0].Stops, flights[0].Stops
	for _, f := range flights[1:] {
		minPrice, maxPrice = min(minPrice, f.Price.Amount), max(maxPrice, f.Price.Amount)
		minDur, maxDur = min(minDur, f.Duration), max(maxDur, f.Duration)
		minStops, maxStops = min(minStops, f.Stops), max(maxStops, f.Stops)
	}

	for i := range flights {
		f := &flights[i]
		price := normalize(float64(f.Price.Amount), float64(minPrice), float64(maxPrice))
		dur := normalize(f.Duration.Minutes(), minDur.Minutes(), maxDur.Minutes())
		stops := normalize(float64(f.Stops), float64(minStops), float64(maxStops))
		f.Score = 100 * (1 - (w.Price*price + w.Duration*dur + w.Stops*stops))
	}
}

// normalize maps v from [lo, hi] to [0, 1].
func normalize(v, lo, hi float64) float64 {
	if hi == lo {
		return 0
	}
	return (v - lo) / (hi - lo)
}
