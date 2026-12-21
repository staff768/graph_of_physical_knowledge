package main

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"sync"
	"time"

	"graph_of_physical_knowledge/internal/llm"
)

// Instrument the underlying provider, after admission by the shared limiter.
type callStats struct {
	llm.Client
	start        time.Time
	mu           sync.Mutex
	active, peak int
	calls        []call
}

type call struct {
	Task      string `json:"task"`
	Start     int64  `json:"startMs"`
	End       int64  `json:"endMs"`
	Status    int    `json:"status"`
	Truncated bool   `json:"truncated,omitempty"`
	llm.Usage
}

func (s *callStats) Complete(ctx context.Context, req llm.Request) (llm.Response, error) {
	s.mu.Lock()
	s.active++
	s.peak = max(s.active, s.peak)
	c := call{Task: req.Task, Start: time.Since(s.start).Milliseconds(), Status: 200}
	s.mu.Unlock()
	resp, err := s.Client.Complete(ctx, req)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.active--
	c.End = time.Since(s.start).Milliseconds()
	c.Truncated = resp.Truncated
	c.Usage = resp.Usage
	if err != nil {
		c.Status = 0
		var api *llm.APIError
		if errors.As(err, &api) {
			c.Status = api.Status
		}
	}
	s.calls = append(s.calls, c)
	return resp, err
}

func (s *callStats) save(path string, elapsed time.Duration, usage llm.Usage) error {
	raw, err := json.MarshalIndent(map[string]any{
		"model":     s.Name(),
		"elapsedMs": elapsed.Milliseconds(),
		"peak":      s.peak,
		"calls":     s.calls,
		"usage":     usage,
	}, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, raw, 0644)
}
