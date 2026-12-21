package builder

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"sync"

	"graph_of_physical_knowledge/internal/domain"
	"graph_of_physical_knowledge/internal/llm"
)

// FromEnv builds a shared provider budget for both stages and the story API.
// A manually constructed zero-value concurrency setting remains sequential.
func FromEnv(client llm.Client) (*Builder, error) {
	limit := func(name string) (int, error) {
		raw := os.Getenv(name)
		if raw == "" {
			return 4, nil
		}
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 || n > 64 {
			return 0, fmt.Errorf("%s must be between 1 and 64", name)
		}
		return n, nil
	}
	ceiling, err := limit("LLM_MAX_CONCURRENCY")
	if err != nil {
		return nil, err
	}
	extract, err := limit("LLM_EXTRACT_CONCURRENCY")
	if err != nil {
		return nil, err
	}
	link, err := limit("LLM_LINK_CONCURRENCY")
	if err != nil {
		return nil, err
	}
	return &Builder{
		LLM:                llm.NewLimited(client, ceiling),
		ExtractConcurrency: min(extract, ceiling),
		LinkConcurrency:    min(link, ceiling),
	}, nil
}

// runBatches keeps each batch's data private until all workers stop. The caller
// consumes the results in input order, including both halves of a split fragment.
func runBatches[T any](ctx context.Context, count, limit int, stage string, progress Progress, res *Result,
	work func(context.Context, int, *Result, func(string)) (T, error)) ([]T, error) {
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	outputs := make([]T, count)
	stats := make([]Result, count)
	var mu sync.Mutex
	var wg sync.WaitGroup
	var next, done, running int
	// Serialize progress (including retries) so an older snapshot cannot overwrite a newer one.
	notify := func(note string) {
		var batches *domain.BatchProgress
		if count > 1 {
			batches = &domain.BatchProgress{Done: done, Total: count, Running: running}
		}
		progress(stage, note, batches)
	}
	report := func(note string) {
		mu.Lock()
		defer mu.Unlock()
		if ctx.Err() == nil {
			notify(note)
		}
	}
	for range min(count, max(1, limit)) {
		wg.Go(func() {
			for {
				mu.Lock()
				if next == count || ctx.Err() != nil {
					mu.Unlock()
					return
				}
				i := next
				next++
				running++
				mu.Unlock()
				out, err := work(ctx, i, &stats[i], report)
				if err != nil {
					cancel(err)
					return
				}
				outputs[i] = out
				mu.Lock()
				done++
				running--
				if count > 1 && next == count && ctx.Err() == nil {
					notify("")
				}
				mu.Unlock()
			}
		})
	}
	wg.Wait()
	for _, s := range stats {
		res.Usage.InputTokens += s.Usage.InputTokens
		res.Usage.OutputTokens += s.Usage.OutputTokens
		res.Fixes = append(res.Fixes, s.Fixes...)
	}
	return outputs, context.Cause(ctx)
}
