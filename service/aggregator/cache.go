package aggregator

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/zendra/bookcabin_project/model"
)

// Cache is a key/value store. resource/cache implements it with Redis.
type Cache interface {
	Get(ctx context.Context, key string) (val []byte, found bool, err error)
	Set(ctx context.Context, key string, val []byte, ttl time.Duration) error
}

// WithCache turns on caching for ttl.
func (a *Aggregator) WithCache(c Cache, ttl time.Duration) *Aggregator {
	a.cache, a.cacheTTL = c, ttl
	return a
}

// cacheKey returns the cache key for one provider, route, date and cabin.
func cacheKey(provider string, q model.SearchQuery) string {
	return fmt.Sprintf("flights:v1:%s:%s:%s:%s:%s", provider, q.Origin, q.Destination, q.DepartureDate, q.CabinClass)
}

// fromCache reads flights from the cache. Any error counts as a miss.
func (a *Aggregator) fromCache(ctx context.Context, key string) ([]model.Flight, bool) {
	if a.cache == nil {
		return nil, false
	}
	val, found, err := a.cache.Get(ctx, key)
	if err != nil {
		a.log.Warn("cache read failed", "key", key, "error", err)
		return nil, false
	}
	if !found {
		return nil, false
	}
	var flights []model.Flight
	if err := json.Unmarshal(val, &flights); err != nil {
		a.log.Warn("cache entry unreadable", "key", key, "error", err)
		return nil, false
	}
	return flights, true
}

// toCache saves flights to the cache. Any error is only logged.
func (a *Aggregator) toCache(ctx context.Context, key string, flights []model.Flight) {
	if a.cache == nil {
		return
	}
	val, err := json.Marshal(flights)
	if err == nil {
		err = a.cache.Set(ctx, key, val, a.cacheTTL)
	}
	if err != nil {
		a.log.Warn("cache write failed", "key", key, "error", err)
	}
}
