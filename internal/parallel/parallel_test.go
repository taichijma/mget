package parallel

import (
	"context"
	"reflect"
	"sync/atomic"
	"testing"
	"time"
)

func TestMapPreservesOrder(t *testing.T) {
	items := []int{5, 1, 4, 2, 3}
	got := Map(context.Background(), 3, items, func(_ context.Context, n int) int {
		time.Sleep(time.Duration(n) * time.Millisecond)
		return n * 10
	})
	if want := []int{50, 10, 40, 20, 30}; !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestMapBoundsConcurrency(t *testing.T) {
	var inFlight, peak atomic.Int32
	items := make([]int, 20)
	Map(context.Background(), 4, items, func(context.Context, int) struct{} {
		n := inFlight.Add(1)
		for {
			p := peak.Load()
			if n <= p || peak.CompareAndSwap(p, n) {
				break
			}
		}
		time.Sleep(2 * time.Millisecond)
		inFlight.Add(-1)
		return struct{}{}
	})
	if p := peak.Load(); p > 4 || p < 2 {
		t.Fatalf("peak concurrency = %d, want 2..4", p)
	}
}

func TestMapEdgeCases(t *testing.T) {
	if got := Map(context.Background(), 2, []int(nil), func(context.Context, int) int { return 1 }); len(got) != 0 {
		t.Fatalf("got %v", got)
	}
	got := Map(context.Background(), 0, []int{1, 2}, func(_ context.Context, n int) int { return n })
	if !reflect.DeepEqual(got, []int{1, 2}) {
		t.Fatalf("limit 0 should run serially, got %v", got)
	}
}
