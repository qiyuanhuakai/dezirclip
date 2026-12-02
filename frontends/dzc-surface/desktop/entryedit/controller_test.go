package entryedit

import (
	"context"
	"testing"
	"time"

	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
)

var fixtureAuthority = protocol.RuntimeState{ServiceInstanceId: "host", PrivacyEpoch: 4}

func receive[T any](t *testing.T, posted <-chan T) T {
	t.Helper()
	select {
	case value := <-posted:
		return value
	case <-time.After(3 * time.Second):
		t.Fatal("editor work did not complete")
		var zero T
		return zero
	}
}

func testEditor(t *testing.T, read func(context.Context, protocol.DesktopEntryParams, int64, string) (Loaded, error)) *Controller {
	t.Helper()
	editor := NewEdit(t.Context(), fixtureAuthority, protocol.DesktopEntry{Id: -5, Timestamp: 42, ContentType: "text"}, true,
		Ports{Read: read, Fits: func(string, bool) bool { return true }})
	t.Cleanup(editor.Close)
	return editor
}

func TestClosingEntryEditorRejectsQueuedProtectedRead(t *testing.T) {
	read := make(chan protocol.DesktopEntryParams, 1)
	editor := testEditor(t, func(_ context.Context, target protocol.DesktopEntryParams, stamp int64, kind string) (Loaded, error) {
		read <- target
		return Loaded{Text: "revealed draft", Write: func(context.Context, string, bool) error { return nil }}, nil
	})
	posted := make(chan func(), 1)
	editor.Load(func(apply func()) { posted <- apply })
	target := receive(t, read)
	if target.Id != -5 || target.ServiceInstanceId != "host" || target.ExpectedEpoch != 4 || !target.Reveal {
		t.Fatalf("load rebound the original entry: %+v", target)
	}
	apply := receive(t, posted)
	editor.Close()
	apply()
	if got := editor.State(); got != (Snapshot{}) || editor.CanSave(false) {
		t.Fatalf("closed editor accepted protected content: %+v", got)
	}
}

func TestEntryEditorConflictKeepsConfirmedDraft(t *testing.T) {
	type mutation struct {
		body      string
		confirmed bool
	}
	requests := make(chan mutation, 2)
	editor := testEditor(t, func(context.Context, protocol.DesktopEntryParams, int64, string) (Loaded, error) {
		return Loaded{Text: "original", Write: func(_ context.Context, body string, confirmed bool) error {
			requests <- mutation{body, confirmed}
			return ErrConflict
		}}, nil
	})
	loaded := make(chan func(), 1)
	editor.Load(func(apply func()) { loaded <- apply })
	receive(t, loaded)()
	editor.SetDraft(Draft{Kind: "text", Text: "keep this draft"})
	saved := make(chan func() bool, 1)
	post := func(apply func() bool) { saved <- apply }
	if editor.Save(true, post) {
		t.Fatal("private draft saved without confirmation")
	}
	editor.SetDraft(Draft{Kind: "text", Text: "keep this draft", Confirmed: true})
	if !editor.Save(true, post) || editor.Save(true, post) {
		t.Fatal("a confirmed draft must start exactly one save")
	}
	if request := receive(t, requests); request != (mutation{"keep this draft", true}) {
		t.Fatalf("save changed the submitted draft: %+v", request)
	}
	if receive(t, saved)() {
		t.Fatal("a conflict closed the draft")
	}
	if state := editor.State(); state.Draft.Text != "keep this draft" || state.Saving || state.Feedback != Conflict {
		t.Fatalf("conflict was not applied: %+v", state)
	}
	editor.SetDraft(Draft{Kind: "text", Text: "still editable", Confirmed: true})
	if editor.Save(true, post) || editor.State().Feedback != Conflict {
		t.Fatal("requested another write against an obsolete body")
	}
}

func TestEntryEditorAdditionPreservesOriginalTagAndIgnoresLateSave(t *testing.T) {
	type mutation struct {
		scope           protocol.LibraryStateParams
		kind, body, tag string
		confirmed       bool
	}
	requests := make(chan mutation, 1)
	editor := NewAddition(t.Context(), fixtureAuthority, "saved tag", Ports{
		Fits: func(_ string, editing bool) bool { return !editing },
		Add: func(_ context.Context, scope protocol.LibraryStateParams, kind, body, tag string, confirmed bool) error {
			requests <- mutation{scope, kind, body, tag, confirmed}
			return nil
		},
	})
	t.Cleanup(editor.Close)
	editor.SetDraft(Draft{Kind: "code", Text: "manual entry", Confirmed: true})
	posted := make(chan func() bool, 1)
	if !editor.Save(false, func(apply func() bool) { posted <- apply }) {
		t.Fatal("manual addition was rejected")
	}
	expected := mutation{protocol.LibraryStateParams{ServiceInstanceId: "host", ExpectedEpoch: 4}, "code", "manual entry", "saved tag", false}
	if got := receive(t, requests); got != expected {
		t.Fatalf("manual addition changed its arguments: %+v", got)
	}
	if !editor.BoundTo(fixtureAuthority) ||
		editor.BoundTo(protocol.RuntimeState{ServiceInstanceId: "host", PrivacyEpoch: 5}) ||
		editor.BoundTo(protocol.RuntimeState{ServiceInstanceId: "next-host", PrivacyEpoch: 4}) {
		t.Fatal("a replacement authority adopted the draft")
	}
	apply := receive(t, posted)
	editor.Close()
	if apply() || editor.CanSave(false) || editor.State() != (Snapshot{}) || editor.BoundTo(fixtureAuthority) {
		t.Fatal("the late result changed a retired editor")
	}
}
