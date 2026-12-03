package tagedit

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
)

func TestCatalogFormKeepsOriginalHostAndSelection(t *testing.T) {
	state := protocol.RuntimeState{ServiceInstanceId: "host", PrivacyEpoch: 7}
	replaced := protocol.RuntimeState{ServiceInstanceId: "other", PrivacyEpoch: 7}
	form := NewCatalogForm(state, Rename, "Work")
	if form.Value != "Work" || NewCatalogForm(state, Remove, "Password") != nil {
		t.Fatal("initial draft or reserved tag behavior changed")
	}
	form.Value = strings.Repeat("界", 81)
	if change, _ := form.Begin(state, "Work", nil); change != nil || form.Feedback() != NameTooLong {
		t.Fatal("overlong tag was accepted")
	}
	form.Value = " sensitive "
	if change, _ := form.Begin(state, "Work", nil); change != nil || form.Feedback() != ReservedTag {
		t.Fatal("rename into a reserved tag was accepted")
	}
	form.Value = " Notes "
	if change, _ := form.Begin(replaced, "Work", nil); change != nil {
		t.Fatal("an equal epoch on a different Host reused an old draft")
	}
	if change, _ := form.Begin(state, "Other tag", nil); change != nil {
		t.Fatal("a rename used a different selection")
	}
	change, _ := form.Begin(state, "Work", nil)
	if change == nil || change.Scope != scopeOf(state) || change.Action != Rename || change.Name != "Work" || change.NewName != "Notes" {
		t.Fatalf("invalid rename request: %+v", change)
	}
	if duplicate, _ := form.Begin(state, "Work", nil); duplicate != nil {
		t.Fatal("another write began while the original rename was in flight")
	}
	if form.Finish(change, replaced, "Work", nil) {
		t.Fatal("an old receipt was accepted by the new Host")
	}
}

func TestCatalogFormSelectsDuplicateWithoutWriting(t *testing.T) {
	state := protocol.RuntimeState{ServiceInstanceId: "host"}
	form := NewCatalogForm(state, Create, "")
	form.Value = " WoRK "
	if change, existing := form.Begin(state, "", []string{"Work"}); change != nil || existing != "Work" {
		t.Fatalf("duplicate creation did not select original spelling: %+v %q", change, existing)
	}
}

func TestEntryTagFormRejectsConflictsAndWritesOnlyTheBoundEntry(t *testing.T) {
	state := protocol.RuntimeState{ServiceInstanceId: "host", PrivacyEpoch: 3}
	changed := protocol.RuntimeState{ServiceInstanceId: "host", PrivacyEpoch: 4}
	row := protocol.DesktopEntry{Id: 12, Tags: []string{"Work"}}
	form := NewEntryForm(state, row)
	form.Remove("Work")
	if request, _ := form.Begin(changed); request != nil {
		t.Fatal("a stale epoch accepted an entry tag save")
	}
	request, _ := form.Begin(state)
	if request == nil {
		t.Fatal("removing all tags did not prepare the write")
	}
	read := func(_ context.Context, params protocol.DesktopEntryParams) (protocol.DesktopEntry, protocol.RuntimeState, error) {
		if params.Id != row.Id || params.ServiceInstanceId != state.ServiceInstanceId || params.ExpectedEpoch != state.PrivacyEpoch || params.Reveal {
			t.Fatalf("summary used wrong authorization: %+v", params)
		}
		return row, state, nil
	}
	conflict := protocol.DesktopEntry{Id: row.Id, Tags: []string{"New"}}
	err := request.Apply(context.Background(), func(context.Context, protocol.DesktopEntryParams) (protocol.DesktopEntry, protocol.RuntimeState, error) {
		return conflict, state, nil
	}, func(context.Context, protocol.DesktopMutationParams) (int64, error) {
		t.Fatal("conflict overwrote the current tags")
		return 0, nil
	})
	if !errors.Is(err, errEntryChanged) || form.Finish(request, state, err) || form.Feedback() != EntryChanged {
		t.Fatalf("tag edit conflict was not retained: %v", err)
	}
	request, _ = form.Begin(state)
	err = request.Apply(context.Background(), read, func(_ context.Context, params protocol.DesktopMutationParams) (int64, error) {
		if params.Id != row.Id || params.ServiceInstanceId != state.ServiceInstanceId || params.ExpectedEpoch != state.PrivacyEpoch ||
			params.Action != "tags" || params.Tags == nil || *params.Tags == nil || !slices.Equal(*params.Tags, []string{}) {
			t.Fatalf("empty tag list lost its original authorization or array shape: %+v", params)
		}
		return params.Id, nil
	})
	if err != nil || !form.Finish(request, state, nil) {
		t.Fatalf("active selection did not accept the write: %v", err)
	}
}
