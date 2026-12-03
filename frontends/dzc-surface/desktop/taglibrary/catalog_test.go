package taglibrary

import (
	"context"
	"slices"
	"testing"

	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
)

func TestTagCatalogRejectsRetiredReadsAndPreservesUnchangedSnapshot(t *testing.T) {
	var catalog Catalog
	ctx := context.Background()
	state := protocol.RuntimeState{ServiceInstanceId: "original", PrivacyEpoch: 4}
	oldContext, old := catalog.Begin(ctx, state)
	catalog.Invalidate()
	_, current := catalog.Begin(ctx, state)
	if oldContext.Err() == nil || old == nil || current == nil || old == current {
		t.Fatal("invalidating the catalogue did not cancel and retire the old read")
	}
	if catalog.Complete(old, state, NewSnapshot(map[string]uint64{"stale": 1}), nil) || !catalog.Loading() {
		t.Fatal("a retired result displaced the current read")
	}
	counts := map[string]uint64{"z": 5, "work": 2, "Work": 1}
	snapshot := NewSnapshot(counts)
	if !catalog.Complete(current, state, snapshot, nil) || !catalog.Fresh() {
		t.Fatal("the current catalogue result was rejected")
	}
	counts["Work"] = 99
	if result := catalog.Snapshot(); !slices.Equal(slices.Collect(result.Names()), []string{"Work", "work", "z"}) || result.Count("Work") != 1 {
		t.Fatal("the published snapshot did not retain sorted names and original counts")
	}
	revision := catalog.Revision()
	catalog.Invalidate()
	_, current = catalog.Begin(ctx, state)
	if !catalog.Complete(current, state, snapshot, nil) || catalog.Revision() != revision {
		t.Fatal("an identical refresh changed the catalogue revision")
	}
	catalog.Invalidate()
	readContext, current := catalog.Begin(ctx, state)
	replacement := state
	replacement.ServiceInstanceId = "replacement"
	if catalog.Complete(current, replacement, snapshot, nil) || readContext.Err() == nil ||
		catalog.Snapshot().Len() != 0 || catalog.Fresh() {
		t.Fatal("Host replacement with the same privacy epoch kept the former catalogue")
	}
	_, current = catalog.Begin(ctx, replacement)
	replacement.PrivacyEpoch++
	if catalog.Complete(current, replacement, snapshot, nil) || catalog.Fresh() {
		t.Fatal("a result survived a change of privacy epoch")
	}
}
