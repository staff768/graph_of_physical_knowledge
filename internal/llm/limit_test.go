package llm

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"testing/synctest"
	"time"
)

func TestLimitedCeilingAndCancellation(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c := NewLimited(Stub{}, 2)
		for range 2 {
			if err := c.acquire(t.Context()); err != nil {
				t.Fatal(err)
			}
		}
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		wait := make(chan error, 1)
		go func() { wait <- c.acquire(ctx) }()
		synctest.Wait()
		if len(wait) != 0 {
			t.Fatal("exceeded shared ceiling")
		}
		cancel()
		if !errors.Is(<-wait, context.Canceled) {
			t.Fatal("queued request did not cancel")
		}
		go func() { wait <- c.acquire(t.Context()) }()
		synctest.Wait()
		c.release(nil)
		if err := <-wait; err != nil {
			t.Fatal(err)
		}
		c.release(nil)
		c.release(nil)
		if c.active != 0 {
			t.Fatal("leaked permits")
		}
	})
}

func TestLimited429PausesAndRecovers(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c := NewLimited(Stub{}, 4)
		for range 2 {
			if err := c.acquire(t.Context()); err != nil {
				t.Fatal(err)
			}
		}
		start := time.Now()
		c.release(&APIError{Status: 429, RetryAfter: retryAfter("5")})
		c.release(&APIError{Status: 429})
		if c.window != 2 {
			t.Fatalf("window after one wave of 429s = %d", c.window)
		}
		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()
		if !errors.Is(c.acquire(ctx), context.DeadlineExceeded) {
			t.Fatal("deadline ignored during cooldown")
		}
		for i := range 8 {
			if err := c.acquire(t.Context()); err != nil {
				t.Fatal(err)
			}
			if time.Since(start) != 5*time.Second {
				t.Fatalf("cooldown %v", time.Since(start))
			}
			c.release(nil)
			if i == 3 && c.window != 3 {
				t.Fatal("expected gradual recovery")
			}
		}
		if c.window != 4 {
			t.Fatal("ceiling did not recover")
		}
		date := time.Now().UTC().Truncate(time.Second).Add(10 * time.Second)
		if retryAfter(date.Format(http.TimeFormat)) != time.Until(date) || retryAfter("invalid") != 0 {
			t.Fatal("Retry-After parsing failed")
		}
	})
}
