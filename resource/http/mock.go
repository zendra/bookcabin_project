package httpclient

import (
	"context"
	"time"
)

// mock fakes the provider API with a random delay and failure rate.
func (c *Client) mock(ctx context.Context) ([]byte, error) {
	timer := time.NewTimer(c.mockDelay())
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return nil, c.fail("%w", ctx.Err()) // like a real call cut short
	case <-timer.C:
	}

	if c.randFloat() < c.cfg.Mock.FailRate {
		return nil, c.fail("%w (simulated)", ErrUnavailable)
	}
	return []byte(c.cfg.Mock.Payload), nil
}

// mockDelay returns a random delay between DelayMin and DelayMax.
func (c *Client) mockDelay() time.Duration {
	lo, hi := c.cfg.Mock.DelayMin(), c.cfg.Mock.DelayMax()
	if hi <= lo {
		return lo
	}
	return lo + time.Duration(c.randFloat()*float64(hi-lo))
}
