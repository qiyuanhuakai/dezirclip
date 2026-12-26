package preview

import (
	"context"
	"errors"
	"testing"
)

func TestInvalidatePreviewKeepsOtherReadsAndWaitsForCancelledWorkers(t *testing.T) {
	var c Cache[int, string]
	first := c.Begin(t.Context(), 1)
	second := c.Begin(t.Context(), 2)
	third := c.Begin(t.Context(), 3)
	if first == nil || second == nil || third == nil {
		t.Fatal("three visible reads should fit")
	}
	c.Invalidate(func(id int) bool { return id == 2 })
	if !errors.Is(second.Context().Err(), context.Canceled) || first.Context().Err() != nil || third.Context().Err() != nil {
		t.Fatal("partial invalidation did not retire only the changed preview")
	}
	if c.Begin(t.Context(), 2) != nil || c.Begin(t.Context(), 4) != nil {
		t.Fatal("started new reads before the cancelled worker reported completion")
	}
	if !c.Complete(second, "old body") {
		t.Fatal("cancelled worker did not free its reading slot")
	}
	if _, ready := c.Lookup(2); ready {
		t.Fatal("cancelled worker put an old body in the cache")
	}
	replacement := c.Begin(t.Context(), 2)
	if replacement == nil || c.Complete(second, "stray completion") || c.Begin(t.Context(), 2) != nil {
		t.Fatal("old result removed the replacement reservation")
	}
	c.Complete(replacement, "current body")
	c.Complete(first, "retained")
	c.Complete(third, "also retained")
	c.Invalidate(func(id int) bool { return id == 3 })
	if got, ok := c.Lookup(2); !ok || got != "current body" {
		t.Fatalf("unrelated result lost after invalidation, got %q", got)
	}
	if _, ready := c.Lookup(3); ready {
		t.Fatal("changed cached preview survived invalidation")
	}
}

func TestPreviewReadersRetireWithThePresentation(t *testing.T) {
	var hidden, reopened Cache[int, string]
	ctx, hide := context.WithCancel(t.Context())
	old := hidden.Begin(ctx, 9)
	hide()
	hidden.Invalidate(nil)
	if opened := hidden.Begin(ctx, 10); opened != nil {
		t.Fatal("hidden presentation started another read")
	}
	current := reopened.Begin(t.Context(), 9)
	if reopened.Complete(old, "retired") || current.Context().Err() != nil {
		t.Fatal("hidden worker touched the reopened presentation")
	}
	if !hidden.Complete(old, "retired") {
		t.Fatal("hidden worker failed to release its own slot")
	}
	if _, ready := hidden.Lookup(9); ready {
		t.Fatal("hidden presentation cached a retired result")
	}
	if !reopened.Complete(current, "reopened") {
		t.Fatal("reopened presentation failed to accept its own result")
	}
}

func TestByteBudgetEvictsOldestAndAccountsForRetiredReads(t *testing.T) {
	var c Cache[int, string]
	load := func(k, cost int) {
		t.Helper()
		r := c.Begin(t.Context(), k)
		if !c.Pending(k) || !c.CompleteSized(r, "image", cost, 10) || c.Pending(k) {
			t.Fatal("incorrect load state")
		}
	}
	load(1, 5)
	load(2, 4)
	c.Lookup(1)
	load(3, 3)
	if _, ok := c.Lookup(2); ok || c.bytes != 8 {
		t.Fatal("visible item was evicted or bytes were not released")
	}
	load(3, 4)
	load(4, 11)
	if _, ok := c.Lookup(4); ok || c.bytes != 9 {
		t.Fatal("oversized result evicted unrelated entries")
	}
	retired := c.Begin(t.Context(), 7)
	c.Invalidate(func(k int) bool { return k == 3 || k == 7 })
	c.CompleteSized(retired, "retired", 7, 10)
	if c.bytes != 5 {
		t.Fatal("incorrect cost after invalidation")
	}
	c.Invalidate(nil)
	if c.bytes != 0 || len(c.recent) != 0 {
		t.Fatal("cache not released")
	}
}
