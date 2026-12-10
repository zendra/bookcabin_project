package aggregator

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/zendra/bookcabin_project/model"
	"github.com/zendra/bookcabin_project/service/provider"
)

// The real adapters must satisfy the interface this package owns.
var (
	_ FlightProvider = (*provider.GarudaAdapter)(nil)
	_ FlightProvider = (*provider.LionAdapter)(nil)
	_ FlightProvider = (*provider.BatikAdapter)(nil)
	_ FlightProvider = (*provider.AirAsiaAdapter)(nil)
)

var (
	quiet = slog.New(slog.NewTextHandler(io.Discard, nil))
	query = model.SearchQuery{Origin: "CGK", Destination: "DPS"}
)

// fake is a FlightProvider that answers with fn and counts its calls.
type fake struct {
	name string
	fn   func(ctx context.Context) ([]model.Flight, error)

	mu    sync.Mutex
	calls int
}

func (f *fake) Name() string { return f.name }

func (f *fake) Search(ctx context.Context, _ model.SearchQuery) ([]model.Flight, error) {
	f.mu.Lock()
	f.calls++
	f.mu.Unlock()
	return f.fn(ctx)
}

// ok answers after delay with two flights named after the provider (respects ctx).
func ok(name string, delay time.Duration) *fake {
	return &fake{name: name, fn: func(ctx context.Context) ([]model.Flight, error) {
		select {
		case <-time.After(delay):
			return []model.Flight{{FlightNumber: name + "1"}, {FlightNumber: name + "2"}}, nil
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}}
}

// failing always returns err.
func failing(name string, err error) *fake {
	return &fake{name: name, fn: func(context.Context) ([]model.Flight, error) { return nil, err }}
}

func src(p FlightProvider, timeout time.Duration) Source {
	return Source{Provider: p, Timeout: timeout}
}

func numbers(fs []model.Flight) string {
	var s []string
	for _, f := range fs {
		s = append(s, f.FlightNumber)
	}
	return strings.Join(s, ",")
}

func TestSearch_CombinesInRegistrationOrder(t *testing.T) {
	// B finishes first, but results follow registration order: A, B, C.
	res := New(time.Second, quiet,
		src(ok("A", 30*time.Millisecond), time.Second),
		src(ok("B", 0), time.Second),
		src(ok("C", 15*time.Millisecond), time.Second),
	).Search(context.Background(), query)

	if got := numbers(res.Flights); got != "A1,A2,B1,B2,C1,C2" {
		t.Errorf("flights = %s", got)
	}
	if res.Queried() != 3 || res.Succeeded() != 3 || res.Failed() != 0 {
		t.Errorf("counts = %d/%d/%d", res.Queried(), res.Succeeded(), res.Failed())
	}
}

func TestSearch_RunsInParallel(t *testing.T) {
	agg := New(time.Second, quiet,
		src(ok("A", 100*time.Millisecond), time.Second),
		src(ok("B", 100*time.Millisecond), time.Second),
		src(ok("C", 100*time.Millisecond), time.Second),
	)
	start := time.Now()
	agg.Search(context.Background(), query)
	if elapsed := time.Since(start); elapsed > 250*time.Millisecond {
		t.Errorf("took %s; three 100ms providers must run in parallel (≈100ms, not 300ms)", elapsed)
	}
}

func TestSearch_PartialResults(t *testing.T) {
	res := New(time.Second, quiet,
		src(ok("A", 0), time.Second),
		src(failing("Bad", errors.New("boom")), time.Second),
	).Search(context.Background(), query)

	if got := numbers(res.Flights); got != "A1,A2" {
		t.Errorf("flights = %s, want A1,A2", got)
	}
	if res.Succeeded() != 1 || res.Failed() != 1 {
		t.Errorf("counts = %d ok / %d failed", res.Succeeded(), res.Failed())
	}
	if p := res.Providers[1]; p.Name != "Bad" || p.Err == nil {
		t.Errorf("failed provider = %+v", p)
	}
}

func TestSearch_FailedProviderIsCalledOnce(t *testing.T) {
	// Like AirAsia's simulated 503: no retry, the provider just counts as failed.
	sentinel := errors.New("503")
	p := failing("AirAsia", sentinel)
	res := New(time.Second, quiet, src(p, time.Second)).Search(context.Background(), query)
	if p.calls != 1 {
		t.Errorf("calls = %d, want 1", p.calls)
	}
	if !errors.Is(res.Providers[0].Err, sentinel) {
		t.Errorf("err = %v, want the provider's error", res.Providers[0].Err)
	}
}

func TestSearch_ProviderTimeout(t *testing.T) {
	// Like Batik at its slowest, against a tight per-provider timeout.
	start := time.Now()
	res := New(time.Second, quiet,
		src(ok("Slow", 500*time.Millisecond), 50*time.Millisecond),
		src(ok("Fast", 0), time.Second),
	).Search(context.Background(), query)

	if elapsed := time.Since(start); elapsed > 300*time.Millisecond {
		t.Errorf("took %s; the slow provider must be cut at its 50ms timeout", elapsed)
	}
	if !errors.Is(res.Providers[0].Err, context.DeadlineExceeded) {
		t.Errorf("slow: err = %v", res.Providers[0].Err)
	}
	if numbers(res.Flights) != "Fast1,Fast2" {
		t.Errorf("flights = %s", numbers(res.Flights))
	}
}

func TestSearch_GlobalTimeout(t *testing.T) {
	// Each provider allows 5s, but the whole search allows only 100ms.
	start := time.Now()
	res := New(100*time.Millisecond, quiet,
		src(ok("Slow", time.Second), 5*time.Second),
		src(ok("Fast", 0), 5*time.Second),
	).Search(context.Background(), query)

	if elapsed := time.Since(start); elapsed > 400*time.Millisecond {
		t.Errorf("took %s; must stop at the 100ms global timeout", elapsed)
	}
	if res.Failed() != 1 || numbers(res.Flights) != "Fast1,Fast2" {
		t.Errorf("failed = %d, flights = %s", res.Failed(), numbers(res.Flights))
	}
}

func TestSearch_PanicIsRecovered(t *testing.T) {
	boom := &fake{name: "Boom", fn: func(context.Context) ([]model.Flight, error) {
		panic("nil map write")
	}}
	res := New(time.Second, quiet,
		src(boom, time.Second),
		src(ok("A", 0), time.Second),
	).Search(context.Background(), query)

	if err := res.Providers[0].Err; err == nil || !strings.Contains(err.Error(), "provider panicked: nil map write") {
		t.Errorf("err = %v", err)
	}
	if numbers(res.Flights) != "A1,A2" {
		t.Errorf("flights = %s", numbers(res.Flights))
	}
}

func TestSearch_ParentContextCanceled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel() // e.g. the client disconnected
	res := New(time.Second, quiet,
		src(ok("A", 200*time.Millisecond), time.Second),
		src(ok("B", 200*time.Millisecond), time.Second),
	).Search(ctx, query)

	for _, p := range res.Providers {
		if !errors.Is(p.Err, context.Canceled) {
			t.Errorf("%s: err = %v, want context.Canceled", p.Name, p.Err)
		}
	}
}
