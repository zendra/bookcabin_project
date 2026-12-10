// Package httpclient calls the airline provider APIs. For now they are all mocked.
package httpclient

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand/v2"
	"time"

	"golang.org/x/time/rate"

	"github.com/zendra/bookcabin_project/config"
	"github.com/zendra/bookcabin_project/service/provider"
)

// ErrUnavailable means the provider can't answer right now. Only this error is retried.
var ErrUnavailable = errors.New("service temporarily unavailable")

// Client is the shared caller of one provider.
type Client struct {
	provider string // display name, used in errors
	cfg      config.ProviderConfig
	limiter  *rate.Limiter // shared by every search, so it limits the whole process
	// randFloat returns a number in [0, 1). Tests can replace it.
	randFloat func() float64
}

// NewClient creates the shared caller for one provider.
func NewClient(provider string, cfg config.ProviderConfig) *Client {
	return &Client{
		provider:  provider,
		cfg:       cfg,
		limiter:   newLimiter(cfg.RateLimit),
		randFloat: rand.Float64, // goroutine-safe
	}
}

// newLimiter builds the provider's rate limiter. 0 requests per second means no limit.
func newLimiter(cfg config.RateLimitConfig) *rate.Limiter {
	if cfg.RequestsPerSecond <= 0 {
		return rate.NewLimiter(rate.Inf, 0)
	}
	burst := cfg.Burst
	if burst < 1 {
		burst = 1 // at least one call must get through
	}
	return rate.NewLimiter(rate.Limit(cfg.RequestsPerSecond), burst)
}

// fetch returns the provider's raw search response body, retrying with backoff while the provider is unavailable.
func (c *Client) fetch(ctx context.Context, req provider.SearchRequest) ([]byte, error) {
	attempts := c.cfg.Retry.MaxAttempts
	if attempts < 1 {
		attempts = 1
	}
	backoff := c.cfg.Retry.InitialBackoff()

	for attempt := 1; ; attempt++ {
		body, err := c.call(ctx, req)
		if err == nil || !errors.Is(err, ErrUnavailable) {
			return body, err // success, or an error a retry can't fix
		}
		if attempt == attempts && attempts == 1 {
			return nil, err // no retry configured
		}
		if attempt == attempts {
			return nil, fmt.Errorf("%w (after %d attempts)", err, attempts)
		}
		if err := sleep(ctx, backoff); err != nil {
			return nil, c.fail("waiting to retry: %w", err)
		}
		backoff = c.nextBackoff(backoff)
	}
}

// call waits for the rate limiter, then makes one API call.
func (c *Client) call(ctx context.Context, req provider.SearchRequest) ([]byte, error) {
	if err := c.limiter.Wait(ctx); err != nil {
		return nil, c.fail("rate limit: %w", err) // the timeout ends before a slot is free
	}
	if c.cfg.UseMock {
		return c.mock(ctx)
	}

	// If mock is inactive, put the real HTTP call here.
	return nil, c.fail("real API call is not implemented; set use_mock: true")
}

// nextBackoff doubles the backoff, up to MaxBackoff.
func (c *Client) nextBackoff(d time.Duration) time.Duration {
	d *= 2
	if limit := c.cfg.Retry.MaxBackoff(); limit > 0 && d > limit {
		d = limit
	}
	return d
}

// sleep waits for d, or until ctx is done.
func sleep(ctx context.Context, d time.Duration) error {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

// decode unmarshals a provider response body into out.
func (c *Client) decode(body []byte, out any) error {
	if err := json.Unmarshal(body, out); err != nil {
		return c.fail("decode response: %w", err)
	}
	return nil
}

// fail returns an error that starts with the provider name.
func (c *Client) fail(format string, args ...any) error {
	return fmt.Errorf(c.provider+": "+format, args...)
}
