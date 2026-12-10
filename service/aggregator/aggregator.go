// Package aggregator searches every provider at the same time and combines the results.
package aggregator

import (
	"context"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/zendra/bookcabin_project/model"
)

// New creates the aggregator.
func New(globalTimeout time.Duration, log *slog.Logger, sources ...Source) *Aggregator {
	return &Aggregator{sources: sources, globalTimeout: globalTimeout, log: log}
}

// Search asks every provider at once and waits for all of them.
func (a *Aggregator) Search(ctx context.Context, q model.SearchQuery) Result {
	ctx, cancel := context.WithTimeout(ctx, a.globalTimeout)
	defer cancel()

	results := make([]ProviderResult, len(a.sources))
	var wg sync.WaitGroup
	for i, s := range a.sources {
		wg.Add(1)
		go func() {
			defer wg.Done()
			results[i] = a.searchOne(ctx, s, q) // each goroutine writes its own index
		}()
	}
	wg.Wait()

	var flights []model.Flight
	for _, r := range results {
		if r.Err != nil {
			a.log.Warn("provider failed", "provider", r.Name, "error", r.Err)
			continue
		}
		flights = append(flights, r.Flights...)
	}
	return Result{Flights: flights, Providers: results}
}

// searchOne gets one provider's flights, from the cache or the provider.
func (a *Aggregator) searchOne(ctx context.Context, s Source, q model.SearchQuery) ProviderResult {
	ctx, cancel := context.WithTimeout(ctx, s.Timeout)
	defer cancel()

	name := s.Provider.Name()
	key := cacheKey(name, q)
	if flights, ok := a.fromCache(ctx, key); ok {
		return ProviderResult{Name: name, Flights: flights, CacheHit: true}
	}

	flights, err := callSafely(ctx, s.Provider, q)
	if err == nil {
		a.toCache(ctx, key, flights)
	}
	return ProviderResult{Name: name, Flights: flights, Err: err}
}

// callSafely turns a provider panic into an error, so it can't crash the server.
func callSafely(ctx context.Context, p FlightProvider, q model.SearchQuery) (flights []model.Flight, err error) {
	defer func() {
		if r := recover(); r != nil {
			flights, err = nil, fmt.Errorf("provider panicked: %v", r)
		}
	}()
	return p.Search(ctx, q)
}
