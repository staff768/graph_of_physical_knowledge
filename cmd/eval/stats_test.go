package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"graph_of_physical_knowledge/internal/llm"
)

type rateLimited struct{ llm.Stub }

func (rateLimited) Complete(context.Context, llm.Request) (llm.Response, error) {
	return llm.Response{}, &llm.APIError{Status: 429, Body: "private response body"}
}

func TestStatsMeasureAdmittedRequestsOnly(t *testing.T) {
	s := &callStats{Client: rateLimited{}, start: time.Now()}
	c := llm.NewLimited(s, 2)
	req := llm.Request{Task: "extract", Messages: []llm.Message{{Text: "private request"}}}
	_, _ = c.Complete(t.Context(), req)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	_, _ = c.Complete(ctx, req)
	path := filepath.Join(t.TempDir(), "stats.json")
	if err := s.save(path, time.Second, llm.Usage{}); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var result struct {
		Peak  int
		Calls []call
	}
	if err := json.Unmarshal(raw, &result); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "private") || result.Peak != 1 || len(result.Calls) != 1 || result.Calls[0].Status != 429 {
		t.Fatal("incorrect or unsafe call statistics")
	}
}
