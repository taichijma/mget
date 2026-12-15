// Package parallel runs bounded, order-preserving concurrent work.
package parallel

import (
	"context"
	"sync"
)

// Map calls fn for every item with at most limit calls in flight and returns
// the results in input order. fn should honour ctx; Map itself never drops
// items, so every input gets a result even after ctx is cancelled.
func Map[T, R any](ctx context.Context, limit int, items []T, fn func(context.Context, T) R) []R {
	results := make([]R, len(items))
	if limit < 1 {
		limit = 1
	}
	sem := make(chan struct{}, limit)
	var wg sync.WaitGroup
	for i, item := range items {
		wg.Add(1)
		sem <- struct{}{}
		go func() {
			defer func() { <-sem; wg.Done() }()
			results[i] = fn(ctx, item)
		}()
	}
	wg.Wait()
	return results
}
