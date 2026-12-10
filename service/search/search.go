// Package search runs a flight search and returns the sorted results.
package search

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"time"

	"github.com/zendra/bookcabin_project/model"
	"github.com/zendra/bookcabin_project/service/aggregator"
)

// ErrAllProvidersFailed means no provider answered.
var ErrAllProvidersFailed = errors.New("all providers failed")

// Aggregator asks every provider for flights.
type Aggregator interface {
	Search(ctx context.Context, q model.SearchQuery) aggregator.Result
}

// Service runs a flight search.
type Service struct {
	agg     Aggregator
	weights RankingWeights
	log     *slog.Logger
}

// New creates the search service.
func New(agg Aggregator, weights RankingWeights, log *slog.Logger) *Service {
	return &Service{agg: agg, weights: weights, log: log}
}

// Result is the result of one search.
type Result struct {
	Flights  []model.Flight
	Metadata Metadata
}

// Metadata describes how the search went.
type Metadata struct {
	TotalResults       int
	ProvidersQueried   int
	ProvidersSucceeded int
	ProvidersFailed    int
	InvalidFlights     int // dropped by validation
	SearchTime         time.Duration
	CacheHit           bool // every provider was served from the cache
}

// Search runs the pipeline for one search: providers → validate → match → dedup → filter → rank → sort.
func (s *Service) Search(ctx context.Context, q model.SearchQuery) (Result, error) {
	start := time.Now()

	res := s.agg.Search(ctx, q)
	if err := ctx.Err(); err != nil {
		return Result{}, err // the caller gave up (client gone or its deadline)
	}
	if res.Queried() > 0 && res.Succeeded() == 0 {
		return Result{}, ErrAllProvidersFailed
	}

	flights, invalid := validate(s.log, res.Flights)
	flights = filterSearch(flights, q)
	flights = dedup(flights)
	flights = filterRequest(flights, q.Filters)
	rank(flights, s.weights)
	sortFlights(flights, q.Sort)

	return Result{
		Flights: flights,
		Metadata: Metadata{
			TotalResults:       len(flights),
			ProvidersQueried:   res.Queried(),
			ProvidersSucceeded: res.Succeeded(),
			ProvidersFailed:    res.Failed(),
			InvalidFlights:     invalid,
			SearchTime:         time.Since(start),
			CacheHit:           res.CacheHit(),
		},
	}, nil
}

// SearchMulti runs several searches at the same time; it fails if any one fails.
func (s *Service) SearchMulti(ctx context.Context, queries []model.SearchQuery) ([]Result, error) {
	results := make([]Result, len(queries))
	errs := make([]error, len(queries))

	var wg sync.WaitGroup
	for i, q := range queries {
		wg.Add(1)
		go func() {
			defer wg.Done()
			results[i], errs[i] = s.Search(ctx, q) // each goroutine writes its own index
		}()
	}
	wg.Wait()

	for _, err := range errs {
		if err != nil {
			return nil, err // the trip needs every search
		}
	}
	return results, nil
}
