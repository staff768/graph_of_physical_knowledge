package llm

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"sync"
	"time"
)

// Limited shares one ceiling across calls to the same provider. A 429 pauses
// admission and halves the window. Already running requests are allowed to finish.
type Limited struct {
	Client
	mu                                 sync.Mutex
	ceiling, window, active, successes int
	pauseUntil                         time.Time
	changed                            chan struct{}
}

func NewLimited(client Client, limit int) *Limited {
	limit = max(1, limit)
	return &Limited{Client: client, ceiling: limit, window: limit, changed: make(chan struct{})}
}

func (c *Limited) acquire(ctx context.Context) error {
	for {
		c.mu.Lock()
		if err := ctx.Err(); err != nil {
			c.mu.Unlock()
			return err
		}
		delay := time.Until(c.pauseUntil)
		if delay <= 0 && c.active < c.window {
			c.active++
			c.mu.Unlock()
			return nil
		}
		changed := c.changed
		c.mu.Unlock()
		if delay > 0 {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(delay):
			}
		} else {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-changed:
			}
		}
	}
}

func (c *Limited) release(err error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.active--
	var api *APIError
	now := time.Now()
	if errors.As(err, &api) && api.Status == http.StatusTooManyRequests {
		if !now.Before(c.pauseUntil) {
			c.window = max(1, c.window/2)
		}
		c.successes = 0
		until := now.Add(max(2*time.Second, api.RetryAfter))
		if until.After(c.pauseUntil) {
			c.pauseUntil = until
		}
	} else if err == nil && c.window < c.ceiling && !now.Before(c.pauseUntil) {
		c.successes++
		if c.successes >= max(4, c.window) {
			c.window++
			c.successes = 0
		}
	}
	close(c.changed)
	c.changed = make(chan struct{})
}

func (c *Limited) Complete(ctx context.Context, req Request) (Response, error) {
	if err := c.acquire(ctx); err != nil {
		return Response{}, err
	}
	resp, err := c.Client.Complete(ctx, req)
	c.release(err)
	return resp, err
}

func retryAfter(raw string) time.Duration {
	if n, err := strconv.ParseUint(raw, 10, 31); err == nil {
		return time.Duration(n) * time.Second
	}
	if at, err := http.ParseTime(raw); err == nil {
		return max(0, time.Until(at))
	}
	return 0
}
