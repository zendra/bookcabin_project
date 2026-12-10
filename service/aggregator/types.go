package aggregator

import (
	"log/slog"
	"time"

	"github.com/zendra/bookcabin_project/model"
)

// Source is a provider with its timeout.
type Source struct {
	Provider FlightProvider
	Timeout  time.Duration // includes the cache lookup
}

// ProviderResult is the result of one provider.
type ProviderResult struct {
	Name     string
	Flights  []model.Flight
	Err      error // nil means it worked
	CacheHit bool  // true if served from the cache
}

// Result is the result of one search.
type Result struct {
	Flights   []model.Flight   // in registration order
	Providers []ProviderResult // one per provider, in registration order
}

// Queried returns how many providers were asked.
func (r Result) Queried() int { return len(r.Providers) }

// Succeeded returns how many providers worked.
func (r Result) Succeeded() int {
	n := 0
	for _, p := range r.Providers {
		if p.Err == nil {
			n++
		}
	}
	return n
}

// Failed returns how many providers failed.
func (r Result) Failed() int { return r.Queried() - r.Succeeded() }

// CacheHit reports whether every provider was served from the cache.
func (r Result) CacheHit() bool {
	for _, p := range r.Providers {
		if !p.CacheHit {
			return false
		}
	}
	return len(r.Providers) > 0
}

// Aggregator sends a search to every provider.
type Aggregator struct {
	sources       []Source
	globalTimeout time.Duration
	cache         Cache         // nil means no cache
	cacheTTL      time.Duration // how long an answer is kept
	log           *slog.Logger
}
