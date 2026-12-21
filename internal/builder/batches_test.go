package builder

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"graph_of_physical_knowledge/internal/document"
	"graph_of_physical_knowledge/internal/domain"
	"graph_of_physical_knowledge/internal/llm"
)

// Match responses to the request, never to the order in which goroutines start.
// The first request of each stage waits for a later one to force actual overlap.
type outOfOrder struct {
	extract, link   chan struct{}
	extracts, links atomic.Int32
}

func (m *outOfOrder) Name() string { return "out-of-order" }
func (m *outOfOrder) Complete(ctx context.Context, r llm.Request) (llm.Response, error) {
	input := r.Messages[1].Text
	var out Draft
	var n int32
	var gate chan struct{}
	switch r.Task {
	case "extract":
		n, gate = m.extracts.Add(1), m.extract
		_, label, ok := strings.Cut(input, "\n[")
		if !ok {
			return llm.Response{}, fmt.Errorf("missing source in %q", input)
		}
		var i int
		if _, err := fmt.Sscanf(label, "%d]", &i); err != nil {
			return llm.Response{}, err
		}
		title := fmt.Sprintf("Раздел номер %d", i)
		// Reuse a local slug in all fragments, like independent model calls do.
		out = Draft{Title: title, Section: "Разделы", Nodes: []DraftNode{{Slug: "item", Type: "concept", Title: title, Summary: title, Source: i}}}
	case "link":
		n, gate = m.links.Add(1), m.link
		first, _, _ := strings.Cut(input, "\n")
		a, b, _ := strings.Cut(first, " ↔ ")
		out.Edges = []DraftEdge{{From: a, To: b, Type: "related", Description: "Проверочная связь"}}
	default:
		return llm.Response{}, fmt.Errorf("unexpected task %s", r.Task)
	}
	if gate != nil {
		switch n {
		case 1:
			select {
			case <-ctx.Done():
				return llm.Response{}, ctx.Err()
			case <-gate:
			}
		case 2:
			close(gate)
		}
	}
	raw, err := json.Marshal(out)
	return llm.Response{Text: string(raw), Usage: llm.Usage{InputTokens: 17, OutputTokens: 23}}, err
}

func batchDocument() document.Document {
	var doc document.Document
	for i := 1; i <= 24; i++ {
		doc.Pages = append(doc.Pages, document.Page{Number: i, File: i - 1, LocalPage: 1, Text: fmt.Sprintf("Раздел номер %d", i)})
	}
	return doc
}

func TestParallelBuildPreservesOrderSourcesAndUsage(t *testing.T) {
	doc := batchDocument()
	// Build reserves the last 15 seconds of the deadline for finalization.
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	serial, err := (&Builder{LLM: &outOfOrder{}}).Build(ctx, doc, nil)
	if err != nil {
		t.Fatal(err)
	}
	model := &outOfOrder{extract: make(chan struct{}), link: make(chan struct{})}
	b := &Builder{LLM: model, ExtractConcurrency: 4, LinkConcurrency: 2}
	last := map[string]domain.BatchProgress{}
	got, err := b.Build(ctx, doc, func(stage, note string, batch *domain.BatchProgress) {
		if batch == nil {
			return
		}
		limit := map[string]int{StageExtracting: 4, StageLinking: 2}[stage]
		if batch.Done < last[stage].Done || batch.Done+batch.Running > batch.Total || batch.Running > limit {
			t.Errorf("%s: invalid progress %+v", stage, batch)
		}
		last[stage] = *batch
	})
	if err != nil {
		t.Fatal(err)
	}
	if model.extracts.Load() != 24 || model.links.Load() < 2 || len(got.Graph.Nodes) != 24 || len(got.Graph.Edges) < 2 {
		t.Logf("fixes=%v, calls=%d", got.Fixes, model.links.Load())
		t.Fatalf("incomplete graph: %d nodes, %d links", len(got.Graph.Nodes), len(got.Graph.Edges))
	}
	if !reflect.DeepEqual(serial, got) {
		t.Error("parallel graph, order, citations, fixes or usage differ from sequential build")
	}
	for i, node := range got.Graph.Nodes {
		if node.SourceLocation == nil || node.SourceLocation.File != i || node.SourceQuote != doc.Pages[i].Text {
			t.Fatalf("node %d: %+v", i, node)
		}
	}
	for _, stage := range []string{StageExtracting, StageLinking} {
		p := last[stage]
		if p.Done == 0 || p.Done != p.Total || p.Running != 0 {
			t.Errorf("%s: final progress %+v", stage, p)
		}
	}
}

func TestRequiredBatchCancelsPeersAndKeepsUsage(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	boom := errors.New("bad fragment")
	ready := make(chan struct{})
	var res Result
	_, err := runBatches(ctx, 10, 2, StageExtracting, func(string, string, *domain.BatchProgress) {}, &res, func(ctx context.Context, i int, r *Result, _ func(string)) (int, error) {
		r.Usage.InputTokens = 5
		if i == 0 {
			select {
			case <-ready:
				return 0, boom
			case <-ctx.Done():
				return 0, ctx.Err()
			}
		}
		if i != 1 {
			t.Errorf("started batch %d after failure", i)
			return 0, boom
		}
		close(ready)
		<-ctx.Done()
		return 0, ctx.Err()
	})
	if !errors.Is(err, boom) || res.Usage.InputTokens != 10 {
		t.Fatalf("err=%v usage=%+v", err, res.Usage)
	}
}

func TestFromEnvStageLimits(t *testing.T) {
	for _, key := range []string{"LLM_EXTRACT_CONCURRENCY", "LLM_LINK_CONCURRENCY", "LLM_MAX_CONCURRENCY"} {
		t.Setenv(key, "")
	}
	b, err := FromEnv(llm.Stub{})
	if err != nil || b.ExtractConcurrency != 4 || b.LinkConcurrency != 4 {
		t.Fatalf("defaults: %+v %v", b, err)
	}
	t.Setenv("LLM_MAX_CONCURRENCY", "3")
	t.Setenv("LLM_EXTRACT_CONCURRENCY", "2")
	b, err = FromEnv(llm.Stub{})
	if err != nil || b.ExtractConcurrency != 2 || b.LinkConcurrency != 3 {
		t.Fatalf("ceiling: %+v %v", b, err)
	}
	for _, value := range []string{"0", "-1", "65", "invalid"} {
		t.Setenv("LLM_LINK_CONCURRENCY", value)
		if _, err := FromEnv(llm.Stub{}); err == nil {
			t.Errorf("accepted %q", value)
		}
	}
}

type failedLink struct {
	outOfOrder
	failOnce atomic.Bool
}

func (m *failedLink) Complete(ctx context.Context, r llm.Request) (llm.Response, error) {
	if r.Task == "link" && m.failOnce.CompareAndSwap(false, true) {
		return llm.Response{Usage: llm.Usage{InputTokens: 11}}, &llm.APIError{Status: 400, Body: "bad group"}
	}
	return m.outOfOrder.Complete(ctx, r)
}

func TestOptionalLinkErrorKeepsOtherGroups(t *testing.T) {
	doc := batchDocument()
	m := &failedLink{}
	res, err := (&Builder{LLM: m, ExtractConcurrency: 2, LinkConcurrency: 4}).Build(t.Context(), doc, nil)
	if err != nil {
		t.Fatal(err)
	}
	successes := int(m.links.Load())
	if successes < 1 || len(res.Graph.Edges) != successes || len(res.Graph.Nodes) != 24 || !strings.Contains(strings.Join(res.Fixes, " "), "bad group") || res.Usage.InputTokens != 17*(24+successes)+11 {
		t.Fatalf("successes=%d, edges=%d, usage=%+v fixes=%v", successes, len(res.Graph.Edges), res.Usage, res.Fixes)
	}
}
