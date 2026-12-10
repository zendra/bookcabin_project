package aggregator

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/zendra/bookcabin_project/model"
)

// memCache is an in-memory Cache. getErr/setErr simulate a broken Redis.
type memCache struct {
	mu     sync.Mutex
	data   map[string][]byte
	ttls   map[string]time.Duration
	getErr error
	setErr error
}

func newMemCache() *memCache {
	return &memCache{data: map[string][]byte{}, ttls: map[string]time.Duration{}}
}

func (c *memCache) Get(_ context.Context, key string) ([]byte, bool, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.getErr != nil {
		return nil, false, c.getErr
	}
	v, ok := c.data[key]
	return v, ok, nil
}

func (c *memCache) Set(_ context.Context, key string, val []byte, ttl time.Duration) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.setErr != nil {
		return c.setErr
	}
	c.data[key], c.ttls[key] = val, ttl
	return nil
}

var cacheQuery = model.SearchQuery{
	Origin: "CGK", Destination: "DPS",
	DepartureDate: model.Date{Year: 2025, Month: 12, Day: 15},
	Passengers:    1, CabinClass: model.CabinEconomy,
}

func TestCache_SecondSearchIsServedFromCache(t *testing.T) {
	cache := newMemCache()
	p := ok("A", 0)
	agg := New(time.Second, quiet, src(p, time.Second)).WithCache(cache, 2*time.Minute)

	first := agg.Search(context.Background(), cacheQuery)
	if first.CacheHit() || first.Providers[0].CacheHit {
		t.Error("first search must be a miss")
	}

	// Different passengers, same route/date/cabin: still the same entry.
	q := cacheQuery
	q.Passengers = 3
	second := agg.Search(context.Background(), q)

	if p.calls != 1 {
		t.Errorf("provider calls = %d, want 1 (second search from cache)", p.calls)
	}
	if !second.CacheHit() || numbers(second.Flights) != "A1,A2" {
		t.Errorf("cache hit = %v, flights = %s", second.CacheHit(), numbers(second.Flights))
	}
	key := "flights:v1:A:CGK:DPS:2025-12-15:economy"
	if cache.ttls[key] != 2*time.Minute {
		t.Errorf("ttl for %s = %v (keys: %v)", key, cache.ttls[key], cache.ttls)
	}
}

func TestCache_KeyedByProviderRouteDateCabin(t *testing.T) {
	agg := New(time.Second, quiet).WithCache(newMemCache(), time.Minute)
	other := cacheQuery
	other.CabinClass = model.CabinBusiness
	if cacheKey("A", cacheQuery) == cacheKey("A", other) || cacheKey("A", cacheQuery) == cacheKey("B", cacheQuery) {
		t.Error("cabin and provider must be part of the key")
	}
	_ = agg
}

func TestCache_FailuresAreNotCached(t *testing.T) {
	cache := newMemCache()
	p := failing("A", errors.New("down"))
	agg := New(time.Second, quiet, src(p, time.Second)).WithCache(cache, time.Minute)

	agg.Search(context.Background(), cacheQuery)
	agg.Search(context.Background(), cacheQuery)
	if p.calls != 2 || len(cache.data) != 0 {
		t.Errorf("calls = %d, entries = %d; a failure must never be cached", p.calls, len(cache.data))
	}
}

func TestCache_PartialHitIsNotACacheHit(t *testing.T) {
	cache := newMemCache()
	a, b := ok("A", 0), ok("B", 0)
	agg := New(time.Second, quiet, src(a, time.Second), src(b, time.Second)).WithCache(cache, time.Minute)
	agg.Search(context.Background(), cacheQuery)
	delete(cache.data, cacheKey("B", cacheQuery)) // B's entry expired

	res := agg.Search(context.Background(), cacheQuery)
	if !res.Providers[0].CacheHit || res.Providers[1].CacheHit || res.CacheHit() {
		t.Errorf("A hit = %v, B hit = %v, overall = %v", res.Providers[0].CacheHit, res.Providers[1].CacheHit, res.CacheHit())
	}
	if a.calls != 1 || b.calls != 2 {
		t.Errorf("calls A = %d, B = %d; only the missing provider is called again", a.calls, b.calls)
	}
}

func TestCache_BrokenCacheFailsOpen(t *testing.T) {
	tests := []struct {
		name  string
		setup func(c *memCache)
	}{
		{"read error", func(c *memCache) { c.getErr = errors.New("connection refused") }},
		{"write error", func(c *memCache) { c.setErr = errors.New("connection refused") }},
		{"unreadable entry", func(c *memCache) { c.data[cacheKey("A", cacheQuery)] = []byte("not json") }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cache := newMemCache()
			tt.setup(cache)
			p := ok("A", 0)
			res := New(time.Second, quiet, src(p, time.Second)).WithCache(cache, time.Minute).Search(context.Background(), cacheQuery)
			if p.calls != 1 || res.Providers[0].Err != nil || numbers(res.Flights) != "A1,A2" {
				t.Errorf("calls = %d, err = %v, flights = %s; must fall back to the provider",
					p.calls, res.Providers[0].Err, numbers(res.Flights))
			}
		})
	}
}

func TestCache_RoundTripKeepsFlightData(t *testing.T) {
	jkt := time.FixedZone("WIB", 7*3600)
	dep := time.Date(2025, 12, 15, 16, 20, 0, 0, jkt)
	arr := dep.Add(4 * time.Hour)
	layover := 75 * time.Minute
	aircraft := "Boeing 737"
	want := model.Flight{
		ID: "JT650_Lion Air", Provider: "Lion Air", FlightNumber: "JT650",
		Airline:   model.Airline{Name: "Lion Air", Code: "JT"},
		Departure: model.Endpoint{Airport: "CGK", City: "Jakarta", Time: dep},
		Arrival:   model.Endpoint{Airport: "DPS", City: "Denpasar", Time: arr},
		Duration:  4 * time.Hour, Stops: 1,
		Segments: []model.Segment{
			{FlightNumber: "JT650", Departure: model.SegmentPoint{Airport: "CGK", Time: &dep}, Arrival: model.SegmentPoint{Airport: "SUB"}},
			{FlightNumber: "JT650", Departure: model.SegmentPoint{Airport: "SUB"}, Arrival: model.SegmentPoint{Airport: "DPS", Time: &arr}, Layover: &layover},
		},
		Price: model.Money{Amount: 780000, Currency: "IDR"}, AvailableSeats: 5,
		CabinClass: model.CabinEconomy, Aircraft: &aircraft, Amenities: []string{"wifi"},
	}
	p := &fake{name: "Lion Air", fn: func(context.Context) ([]model.Flight, error) { return []model.Flight{want}, nil }}
	agg := New(time.Second, quiet, src(p, time.Second)).WithCache(newMemCache(), time.Minute)
	agg.Search(context.Background(), cacheQuery)

	got := agg.Search(context.Background(), cacheQuery).Flights[0]
	if !got.Departure.Time.Equal(dep) || got.Departure.Time.Format(time.RFC3339) != "2025-12-15T16:20:00+07:00" {
		t.Errorf("departure = %s, want same instant and offset", got.Departure.Time.Format(time.RFC3339))
	}
	if got.Segments[0].Arrival.Time != nil || got.Segments[1].Layover == nil || *got.Segments[1].Layover != layover {
		t.Errorf("segments = %+v", got.Segments)
	}
	if got.Aircraft == nil || *got.Aircraft != aircraft || got.Duration != want.Duration || got.Price != want.Price || got.Stops != 1 {
		t.Errorf("got %+v", got)
	}
}

func TestCache_NoCacheConfigured(t *testing.T) {
	p := ok("A", 0)
	agg := New(time.Second, quiet, src(p, time.Second)) // no WithCache
	agg.Search(context.Background(), cacheQuery)
	res := agg.Search(context.Background(), cacheQuery)
	if p.calls != 2 || res.CacheHit() {
		t.Errorf("calls = %d, cache hit = %v; without a cache every search calls the provider", p.calls, res.CacheHit())
	}
}
