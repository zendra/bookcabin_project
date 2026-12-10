package aggregator

import (
	"context"

	"github.com/zendra/bookcabin_project/model"
)

// FlightProvider is a flight source. service/provider implements it.
type FlightProvider interface {
	Name() string
	Search(ctx context.Context, q model.SearchQuery) ([]model.Flight, error)
}
