package httpclient

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/zendra/bookcabin_project/config"
)

// retryClient is a mock with no delay that fails while fails() says so.
// calls counts the API calls (each attempt draws one random number).
func retryClient(retry config.RetryConfig, fails func(call int) bool) (*Client, *int) {
	c := NewClient("Test Air", config.ProviderConfig{
		UseMock: true,
		Retry:   retry,
		Mock:    config.MockConfig{FailRate: 0.5, Payload: `{}`},
	})
	calls := 0
	c.randFloat = func() float64 {
		calls++
		if fails(calls) {
			return 0 // below the fail rate → fail
		}
		return 0.9
	}
	return c, &calls
}

var threeAttempts = config.RetryConfig{MaxAttempts: 3, InitialBackoffMs: 1, MaxBackoffMs: 4}

func TestFetch_RetriesUntilSuccess(t *testing.T) {
	c, calls := retryClient(threeAttempts, func(call int) bool { return call < 3 })
	body, err := c.fetch(context.Background(), testReq)
	if err != nil || string(body) != `{}` {
		t.Fatalf("got %s, %v; want success on the 3rd attempt", body, err)
	}
	if *calls != 3 {
		t.Errorf("calls = %d, want 3", *calls)
	}
}

func TestFetch_GivesUpAfterMaxAttempts(t *testing.T) {
	c, calls := retryClient(threeAttempts, func(int) bool { return true })
	_, err := c.fetch(context.Background(), testReq)
	if !errors.Is(err, ErrUnavailable) || !strings.Contains(err.Error(), "after 3 attempts") {
		t.Errorf("err = %v, want unavailable after 3 attempts", err)
	}
	if *calls != 3 {
		t.Errorf("calls = %d, want 3", *calls)
	}
}

func TestFetch_NoRetryWhenMaxAttemptsIsOneOrZero(t *testing.T) {
	for _, n := range []int{0, 1} {
		c, calls := retryClient(config.RetryConfig{MaxAttempts: n}, func(int) bool { return true })
		_, err := c.fetch(context.Background(), testReq)
		if !errors.Is(err, ErrUnavailable) || strings.Contains(err.Error(), "attempts") {
			t.Errorf("max_attempts %d: err = %v, want the plain unavailable error", n, err)
		}
		if *calls != 1 {
			t.Errorf("max_attempts %d: calls = %d, want 1", n, *calls)
		}
	}
}

func TestFetch_OtherErrorsAreNotRetried(t *testing.T) {
	c := NewClient("Test Air", config.ProviderConfig{UseMock: false, Retry: threeAttempts})
	_, err := c.fetch(context.Background(), testReq)
	if err == nil || !strings.Contains(err.Error(), "not implemented") || strings.Contains(err.Error(), "attempts") {
		t.Errorf("err = %v, want not-implemented without retries", err)
	}
}

func TestFetch_StopsRetryingWhenContextEnds(t *testing.T) {
	slow := config.RetryConfig{MaxAttempts: 3, InitialBackoffMs: 2000}
	c, calls := retryClient(slow, func(int) bool { return true })
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()

	start := time.Now()
	_, err := c.fetch(ctx, testReq)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("err = %v, want DeadlineExceeded", err)
	}
	if time.Since(start) > 500*time.Millisecond || *calls != 1 {
		t.Errorf("took %s with %d calls; the backoff must stop when the context ends", time.Since(start), *calls)
	}
}

func TestNextBackoff_DoublesUpToMax(t *testing.T) {
	c := NewClient("Test Air", config.ProviderConfig{Retry: config.RetryConfig{InitialBackoffMs: 50, MaxBackoffMs: 200}})
	d := c.cfg.Retry.InitialBackoff()
	want := []time.Duration{100 * time.Millisecond, 200 * time.Millisecond, 200 * time.Millisecond}
	for i, w := range want {
		d = c.nextBackoff(d)
		if d != w {
			t.Errorf("step %d: backoff = %s, want %s", i+1, d, w)
		}
	}
}

func TestRateLimit_WaitsForASlot(t *testing.T) {
	// 20 per second, burst 1: the 1st call is free, then one every 50 ms.
	c := NewClient("Test Air", config.ProviderConfig{
		UseMock:   true,
		RateLimit: config.RateLimitConfig{RequestsPerSecond: 20, Burst: 1},
		Mock:      config.MockConfig{Payload: `{}`},
	})
	start := time.Now()
	for i := 0; i < 3; i++ {
		if _, err := c.fetch(context.Background(), testReq); err != nil {
			t.Fatal(err)
		}
	}
	if elapsed := time.Since(start); elapsed < 90*time.Millisecond {
		t.Errorf("3 calls took %s, want >= ~100ms (2 waits of 50ms)", elapsed)
	}
}

func TestRateLimit_FailsWhenNoSlotBeforeTimeout(t *testing.T) {
	// 1 per second, burst 1: the 2nd call can't get a slot within 50 ms.
	c := NewClient("Test Air", config.ProviderConfig{
		UseMock:   true,
		RateLimit: config.RateLimitConfig{RequestsPerSecond: 1, Burst: 1},
		Mock:      config.MockConfig{Payload: `{}`},
	})
	if _, err := c.fetch(context.Background(), testReq); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	_, err := c.fetch(ctx, testReq)
	if err == nil || !strings.Contains(err.Error(), "Test Air: rate limit") {
		t.Errorf("err = %v, want a rate-limit error", err)
	}
}

func TestRateLimit_ZeroMeansNoLimit(t *testing.T) {
	c := NewClient("Test Air", config.ProviderConfig{UseMock: true, Mock: config.MockConfig{Payload: `{}`}})
	start := time.Now()
	for i := 0; i < 100; i++ {
		if _, err := c.fetch(context.Background(), testReq); err != nil {
			t.Fatal(err)
		}
	}
	if elapsed := time.Since(start); elapsed > 200*time.Millisecond {
		t.Errorf("100 calls took %s; no limit was configured", elapsed)
	}
}
