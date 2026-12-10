package httpclient

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/zendra/bookcabin_project/config"
)

func mockClient(m config.MockConfig) *Client {
	return NewClient("Test Air", config.ProviderConfig{UseMock: true, Mock: m})
}

func TestMock_Delay(t *testing.T) {
	c := mockClient(config.MockConfig{DelayMinMs: 100, DelayMaxMs: 200})
	tests := []struct {
		rand float64
		want time.Duration
	}{
		{0, 100 * time.Millisecond},
		{0.5, 150 * time.Millisecond},
		{0.999, 199*time.Millisecond + 900*time.Microsecond},
	}
	for _, tt := range tests {
		c.randFloat = func() float64 { return tt.rand }
		if got := c.mockDelay(); got != tt.want {
			t.Errorf("rand %g: delay = %s, want %s", tt.rand, got, tt.want)
		}
	}

	fixed := mockClient(config.MockConfig{DelayMinMs: 30, DelayMaxMs: 30})
	if got := fixed.mockDelay(); got != 30*time.Millisecond {
		t.Errorf("min == max: delay = %s, want 30ms", got)
	}
}

func TestMock_WaitsForTheDelay(t *testing.T) {
	c := mockClient(config.MockConfig{DelayMinMs: 40, DelayMaxMs: 40, Payload: `{}`})
	start := time.Now()
	if _, err := c.mock(context.Background()); err != nil {
		t.Fatal(err)
	}
	if elapsed := time.Since(start); elapsed < 40*time.Millisecond {
		t.Errorf("returned after %s, want >= 40ms", elapsed)
	}
}

func TestMock_SuccessReturnsPayload(t *testing.T) {
	c := mockClient(config.MockConfig{Payload: `{"status":"ok"}`})
	body, err := c.mock(context.Background())
	if err != nil || string(body) != `{"status":"ok"}` {
		t.Errorf("got %s, %v", body, err)
	}
}

func TestMock_FailRate(t *testing.T) {
	c := mockClient(config.MockConfig{FailRate: 0.1, Payload: `{}`})

	c.randFloat = func() float64 { return 0.05 } // below the rate → fail
	_, err := c.mock(context.Background())
	if err == nil || !strings.Contains(err.Error(), "Test Air: service temporarily unavailable") {
		t.Errorf("rand 0.05 < 0.1: err = %v, want simulated failure", err)
	}

	c.randFloat = func() float64 { return 0.1 } // at the rate → succeed
	if _, err := c.mock(context.Background()); err != nil {
		t.Errorf("rand 0.1 >= 0.1: err = %v, want success", err)
	}
}

// Over many calls the real random source must fail close to the configured rate.
func TestMock_FailRateIsRoughlyRespected(t *testing.T) {
	c := mockClient(config.MockConfig{FailRate: 0.1, Payload: `{}`})
	const n = 5000
	failed := 0
	for range n {
		if _, err := c.mock(context.Background()); err != nil {
			failed++
		}
	}
	if rate := float64(failed) / n; rate < 0.07 || rate > 0.13 {
		t.Errorf("failure rate = %.3f, want about 0.10", rate)
	}
}

func TestMock_ContextCanceledDuringDelay(t *testing.T) {
	c := mockClient(config.MockConfig{DelayMinMs: 2000, DelayMaxMs: 2000, Payload: `{}`})
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()

	start := time.Now()
	_, err := c.mock(ctx)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("want DeadlineExceeded, got %v", err)
	}
	if time.Since(start) > 500*time.Millisecond {
		t.Error("the mock must stop waiting when the context ends")
	}
}

func TestClient_WithoutMockIsNotImplemented(t *testing.T) {
	c := NewClient("Test Air", config.ProviderConfig{UseMock: false, BaseURL: "https://api.example.com"})
	_, err := c.fetch(context.Background(), testReq)
	if err == nil || !strings.Contains(err.Error(), "not implemented") {
		t.Fatalf("want not-implemented error, got %v", err)
	}
}
