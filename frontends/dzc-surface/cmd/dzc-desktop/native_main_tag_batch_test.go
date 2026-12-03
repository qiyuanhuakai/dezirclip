package main

import (
	"context"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/tagedit"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/taglibrary"
)

func TestNativeTagFormsCloseAfterHostReplacementAtTheSameEpoch(t *testing.T) {
	state := protocol.RuntimeState{ServiceInstanceId: "host-a", PrivacyEpoch: 4}
	other := protocol.RuntimeState{ServiceInstanceId: "host-b", PrivacyEpoch: 4}
	tags := &nativeTagLibrary{Navigation: taglibrary.Navigation{Selected: "Work", Sort: "time"}}
	n := nativeMain{tagLibrary: tags, session: context.Background()}
	n.history.Reset(state, n.historyFilter())
	n.startTagDialog(tags, tagedit.Rename)
	dialog := tags.dialog
	if dialog == nil {
		t.Fatal("the original tag form did not open")
	}
	dialog.form.Value = "Notes"
	n.history.Reset(other, n.historyFilter())
	n.commitTagDialog(tags, dialog)
	if tags.dialog != nil || n.mutating {
		t.Fatal("the old catalog form was not dismissed before dispatch")
	}

	editor := &nativeTagEditor{form: tagedit.NewEntryForm(state, protocol.DesktopEntry{Id: 7}), open: true}
	editor.form.Name = "Notes"
	n.tags = editor
	n.saveTags(editor)
	if n.tags != nil || n.mutating {
		t.Fatal("the old entry form was not dismissed before dispatch")
	}
}

func TestNativeTagDeletionKeepsBulkRevealAndSelection(t *testing.T) {
	removed, retained := nativeCardKey{id: 7}, nativeCardKey{id: 9}
	state := protocol.RuntimeState{ServiceInstanceId: "host-a", PrivacyEpoch: 4, HistoryRevision: 6}
	tags := &nativeTagLibrary{Navigation: taglibrary.Navigation{Selected: "Work", Sort: "time"}}
	n := nativeMain{tagLibrary: tags}
	n.history.Reset(state, n.historyFilter())
	setHistoryRows(&n.history, []protocol.DesktopEntry{{Id: 7}, {Id: 9}})
	tags.revealGeneration = n.history.Generation()
	tags.reveal = map[nativeCardKey]bool{removed: true, retained: true}
	tags.batch.model.SetEnabled(true, n.history.Generation())
	tags.batch.model.Toggle(7)
	tags.batch.model.Toggle(9)
	next := state
	next.HistoryRevision++
	next.EventSequence++
	id := int64(7)
	n.applyEvents(protocol.EventsResult{State: next, Events: []protocol.Event{{
		Event: protocol.EventKindEntryDeleted,
		State: next,
		Data:  protocol.EventData{EntryId: &id},
	}}})
	if n.history.Count() != 1 || n.history.Row(0).Id != 9 ||
		tags.revealGeneration != n.history.Generation() || !tags.reveal[retained] || tags.reveal[removed] ||
		tags.batch.model.Generation() != n.history.Generation() || !tags.batch.model.Includes(9) || tags.batch.model.Includes(7) {
		t.Fatalf("deletion reset live tag state: rows=%v, reveal=%v, batch=%+v", historyFixtureRows(&n.history), tags.reveal, tags.batch)
	}
}

func TestNativeTagDeletionWithTagAssociationsKeepsRevealOnFullRefresh(t *testing.T) {
	deleted, excluded := nativeCardKey{id: 7}, nativeCardKey{id: 9}
	state := protocol.RuntimeState{ServiceInstanceId: "host-a", PrivacyEpoch: 4, HistoryRevision: 6}
	tags := &nativeTagLibrary{Navigation: taglibrary.Navigation{Selected: "Work", Sort: "time"}}
	n := nativeMain{tagLibrary: tags}
	n.history.Reset(state, n.historyFilter())
	setHistoryRows(&n.history, []protocol.DesktopEntry{{Id: 7}, {Id: 9}})
	tags.revealGeneration = n.history.Generation()
	tags.reveal = map[nativeCardKey]bool{deleted: true, excluded: true}
	next := state
	next.HistoryRevision += 2
	next.EventSequence++
	id := int64(7)
	n.applyEvents(protocol.EventsResult{State: next, Events: []protocol.Event{{
		Event: protocol.EventKindEntryDeleted,
		State: next,
		Data:  protocol.EventData{EntryId: &id},
	}}})
	if n.history.Count() != 0 || tags.revealGeneration != n.history.Generation() ||
		!tags.reveal[excluded] || tags.reveal[deleted] {
		t.Fatalf("tag reveal choice was lost in the full refresh: rows=%v, reveal=%v", historyFixtureRows(&n.history), tags.reveal)
	}
}

func TestNativeTagBatchIncludesUnloadedMatchesAndPreservesExclusions(t *testing.T) {
	tags := &nativeTagLibrary{Navigation: taglibrary.Navigation{Selected: "Work", Query: "needle", Sort: "time"}}
	n := nativeMain{
		session: context.Background(), tagLibrary: tags,
		preferences: map[string]string{"app.language": "en", "app.arrow_key_selection": "true"},
	}
	seedTagCatalog(t, &n.tagCatalog, map[string]uint64{"Work": 185})
	n.history.Reset(protocol.RuntimeState{ServiceInstanceId: "host-a", PrivacyEpoch: 4, HistoryRevision: 6}, n.historyFilter())
	setHistoryRows(&n.history, []protocol.DesktopEntry{
		{Id: 9, Preview: "A tagged row", ContentType: "text", Tags: []string{"Work"}},
		{Id: 11, Preview: "Another tagged row", ContentType: "text", Tags: []string{"Work"}},
	})
	setHistoryRows(&n.history, historyFixtureRows(&n.history), 185)
	n.cardTagColors = map[string]string{}
	view := ui.NewTester(n.view, 740, 480)
	click := func(label string) {
		t.Helper()
		if err := view.Click(label); err != nil {
			t.Fatalf("%v; visible text: %q", err, view.Texts())
		}
		view.Frame()
	}
	click("Manage")
	click("Select matches")
	if got := tags.batch.model.Count(n.history.Total()); got != 185 || !tags.batch.model.Includes(700) {
		t.Fatalf("select matches = %d; did not include unloaded rows", got)
	}
	click("Select entry: A tagged row")
	if tags.batch.model.Includes(9) || !tags.batch.model.Includes(11) {
		t.Fatal("toggling the row checkbox did not create its exclusion")
	}
	click("A tagged row")
	if !tags.batch.model.Includes(9) {
		t.Fatal("clicking the card did not restore its inclusion")
	}
	click("Select entry: A tagged row")
	view.Key(0, ui.KeyEnter)
	if !tags.batch.model.Includes(9) {
		t.Fatal("Enter did not toggle the focused checkbox")
	}
	view.Key(0, ui.KeyEnter)
	if tags.batch.model.Includes(9) {
		t.Fatal("Enter toggled something other than the focused checkbox")
	}
	n.history.SelectIndex(0)
	n.keyboard = true
	view.Frame()
	view.Key(0, ui.KeyDown)
	if n.history.SelectedIndex() != 1 {
		t.Fatal("Down did not move to the next tag entry")
	}
	view.Frame()
	view.Key(0, ui.KeyEnter)
	if tags.batch.model.Includes(11) {
		t.Fatal("Enter did not toggle the selected row while managing")
	}
	view.Key(0, ui.KeyEnter)
	if !tags.batch.model.Includes(11) {
		t.Fatal("Enter did not restore the selected row")
	}
	click("Delete")
	dialog := tags.batch.pending
	if dialog == nil {
		t.Fatal("delete skipped confirmation")
	}
	if p := dialog.confirmation; p.Tag() != "Work" || !p.All() || p.Count() != 184 {
		t.Fatalf("wrong batch confirmation: %+v", p)
	}
	// A changed history must return to a fresh selection before a delete is sent.
	state := n.history.State()
	state.HistoryRevision++
	setHistoryState(&n.history, state)
	n.deleteTagBatch(tags, dialog)
	if dialog.open || n.mutating || tags.batch.notice != n.text("tag_selection_changed") ||
		tags.batch.model.Count(n.history.Total()) != 0 {
		t.Fatal("the stale confirmation remained actionable")
	}
}

func TestNativeTagEntryDeleteRequiresConfirmation(t *testing.T) {
	tags := &nativeTagLibrary{Navigation: taglibrary.Navigation{Selected: "Work", Sort: "time"}}
	n := nativeMain{
		session: context.Background(), tagLibrary: tags,
		preferences: map[string]string{"app.language": "en", "app.arrow_key_selection": "true"},
	}
	seedTagCatalog(t, &n.tagCatalog, nil)
	n.history.Reset(protocol.RuntimeState{ServiceInstanceId: "fixture", PrivacyEpoch: 1}, n.historyFilter())
	setHistoryRows(&n.history, []protocol.DesktopEntry{{Id: 9, ContentType: "text", Preview: "Tagged fixture", Tags: []string{"Work"}}})
	setHistoryRows(&n.history, historyFixtureRows(&n.history), 1)
	n.cardTagColors = map[string]string{}
	revealed := nativeCardKey{id: 9}
	tags.revealGeneration = n.history.Generation()
	tags.reveal = map[nativeCardKey]bool{revealed: true}

	view := ui.NewTester(n.view, 740, 400)
	view.Key(0, ui.KeyDown)
	view.Key(0, ui.KeyDelete)
	if tags.entryDelete == nil || tags.entryDelete.ref.ID() != 9 || n.mutating {
		t.Fatal("Delete did not request confirmation for the selected row")
	}
	if !tags.reveal[revealed] {
		t.Fatal("Opening the confirmation turned off Reveal All")
	}
	view.Frame()
	if !view.HasText("Are you sure you want to delete this item?") ||
		!view.HasText("Are you sure you want to delete this record?") {
		t.Fatal("the tag entry confirmation did not show its title and message")
	}
	if err := view.Click(n.text("common_cancel")); err != nil || tags.entryDelete != nil || n.mutating {
		t.Fatalf("Cancel did not dismiss the delete request without mutating history: %v", err)
	}
	if !tags.reveal[revealed] {
		t.Fatal("Cancelling the confirmation turned off Reveal All")
	}

	row := n.history.Row(0)
	n.requestRowDeletion(row, n.history.Generation())
	dialog := tags.entryDelete
	n.history.Reflow(n.history.State(), nil)
	n.confirmTagEntryDelete(tags, dialog)
	if dialog.open || n.mutating || n.notice != n.text("tag_selection_changed") {
		t.Fatal("an obsolete selection could still dispatch a deletion")
	}
}

func TestNativeHiddenTagLibraryKeepsNavigationButDismissesActions(t *testing.T) {
	tags := &nativeTagLibrary{
		Navigation: taglibrary.Navigation{Selected: "Work", Sort: "count", Query: "meeting"}, nameQuery: "work",
		railCollapsed: true,
		entryDelete:   &nativeTagEntryDeletion{open: true},
		reveal:        map[nativeCardKey]bool{{id: 7}: true},
	}
	tags.batch.model.SetEnabled(true, 0)
	n := nativeMain{tagLibrary: tags}
	n.stopSession()
	restored := n.tagLibrary
	if restored == nil || restored.Selected != "Work" || restored.Sort != "count" ||
		restored.Query != "meeting" || restored.nameQuery != "work" || !restored.railCollapsed {
		t.Fatalf("tag navigation was lost when retiring the visible session: %+v", restored)
	}
	if restored.batch.model.Enabled() || restored.entryDelete != nil || restored.reveal != nil {
		t.Fatal("an action or reveal survived beyond its presentation session")
	}
}
