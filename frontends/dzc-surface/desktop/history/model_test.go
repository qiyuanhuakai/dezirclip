package history

import (
	"context"
	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
	"testing"
)

func TestHistoryFencesRowsAcrossPresentationAndPrivacyChanges(t *testing.T) {
	state := protocol.RuntimeState{ServiceInstanceId: "host-a", PrivacyEpoch: 7, HistoryRevision: 10}
	var history Model
	filter := Filter{Query: "clipboard", Kind: "text"}
	history.Reset(state, filter)
	first := history.Request()
	initialPage := Page{State: state, Rows: []protocol.DesktopEntry{{Id: 1, Preview: "Fixture"}}, More: true}
	if !history.Apply(first, initialPage) || len(history.rows) != 1 || !history.more {
		t.Fatal("fresh first page did not commit")
	}
	next := history.Request()
	drifted := Page{State: state, Rows: []protocol.DesktopEntry{{Id: 2}}}
	drifted.State.HistoryRevision++
	if history.Apply(next, drifted) || len(history.rows) != 1 {
		t.Fatal("page with a moved cursor committed over the previous revision")
	}

	for _, changed := range []protocol.RuntimeState{
		{ServiceInstanceId: "host-b", PrivacyEpoch: state.PrivacyEpoch, HistoryRevision: state.HistoryRevision},
		{ServiceInstanceId: state.ServiceInstanceId, PrivacyEpoch: state.PrivacyEpoch + 1, HistoryRevision: state.HistoryRevision},
		state,
	} {
		history.Reset(changed, filter)
		if history.Apply(first, initialPage) || len(history.rows) != 0 || history.selected != -1 {
			t.Fatalf("previous presentation committed after reset to %+v", changed)
		}
	}
}

func TestHistoryKeepsNoRowsAcrossUnknownRevisions(t *testing.T) {
	current := protocol.RuntimeState{ServiceInstanceId: "host-a", PrivacyEpoch: 7, HistoryRevision: 10}
	next := current
	next.HistoryRevision += 2
	id := int64(3)
	if _, ok := refreshEntries(current, protocol.EventsResult{State: next, Events: []protocol.Event{
		{Event: protocol.EventKindEntryUpdated, State: next, Data: protocol.EventData{EntryId: &id}},
	}}); ok {
		t.Fatal("an unaccounted-for revision permitted stale rows to remain visible")
	}
	next.HistoryRevision--
	if affected, ok := refreshEntries(current, protocol.EventsResult{State: next, Events: []protocol.Event{
		{Event: protocol.EventKindEntryUpdated, State: next, Data: protocol.EventData{EntryId: &id}},
	}}); !ok || len(affected) != 1 {
		t.Fatal("a changed entry must be dropped pending its new authorized body")
	}
	next.PrivacyEpoch++
	if _, ok := refreshEntries(current, protocol.EventsResult{State: next}); ok {
		t.Fatal("a privacy epoch change permitted stale rows to remain visible")
	}
}

func TestHistoryRangeDoesNotMixRevisions(t *testing.T) {
	state := protocol.RuntimeState{ServiceInstanceId: "host-a", PrivacyEpoch: 7, HistoryRevision: 20}
	for _, drift := range []bool{false, true} {
		request := Request{state: state, refreshLimit: 2}
		page, err := ReadRange(context.Background(), request, func(_ context.Context, request Request) (Page, error) {
			next := state
			if request.offset == 1 && drift {
				next.HistoryRevision++
			}
			return Page{State: next, Rows: []protocol.DesktopEntry{{Id: int64(request.offset) + 1}}, More: request.offset == 0}, nil
		})
		if drift && err == nil || !drift && (err != nil || len(page.Rows) != 2 || page.Rows[1].Id != 2) {
			t.Fatalf("revision drift=%t: collected %+v, err=%v", drift, page, err)
		}
	}
}

func TestPinUpdatesVisibleRowsWithoutDiscardingTheLoadedRange(t *testing.T) {
	state := protocol.RuntimeState{ServiceInstanceId: "host", PrivacyEpoch: 1, HistoryRevision: 20}
	h := Model{state: state, selected: 1, rows: []protocol.DesktopEntry{
		{Id: 7, Preview: "Unchanged"}, {Id: 8, Preview: "Selected"},
	}}
	id := int64(8)
	for _, status := range []string{"pin_set", "pin_cleared"} {
		next := h.state
		next.HistoryRevision++
		events := protocol.EventsResult{State: next, Events: []protocol.Event{{
			Event: protocol.EventKindEntryUpdated, State: next, Data: protocol.EventData{EntryId: &id, Status: &status},
		}}}
		update := h.ApplyEvents(events)
		if !update.HistoryChanged || !update.RetainedRange || len(update.Affected) != 0 {
			t.Fatalf("pin invalidated the visible row: %+v", update)
		}
		if len(h.rows) != 2 || h.SelectedID() != 8 || h.rows[1].Preview != "Selected" ||
			h.rows[1].IsPinned != (status == "pin_set") {
			t.Fatalf("view lost its rows, selection or pin state: %+v", h)
		}
	}
}

func TestHistoryIgnoresLateRevisionAfterAnIndependentPage(t *testing.T) {
	state := protocol.RuntimeState{ServiceInstanceId: "host", PrivacyEpoch: 7, HistoryRevision: 10, EventSequence: 40}
	var h Model
	h.Reset(state, Filter{})
	page := Page{State: state, Rows: []protocol.DesktopEntry{{Id: 7}}}
	page.State.HistoryRevision, page.State.EventSequence = 11, 41
	if !h.Apply(h.Request(), page) {
		t.Fatal("the independent page should advance the initial revision")
	}
	h.SelectID(7)
	generation := h.Generation()

	stale := h.ApplyEvents(protocol.EventsResult{State: state})
	if stale.HistoryChanged || stale.SessionChanged || h.State() != page.State ||
		h.Count() != 1 || h.SelectedID() != 7 || h.Generation() != generation {
		t.Fatalf("late event changed the accepted presentation: update=%+v, model=%+v", stale, h)
	}

	resync := h.ApplyEvents(protocol.EventsResult{State: state, ResyncRequired: true})
	if !resync.HistoryChanged || resync.RetainedRange || h.State() != page.State ||
		h.Count() != 0 || h.Generation() == generation {
		t.Fatalf("resync did not retire the range at its latest revision: update=%+v, model=%+v", resync, h)
	}
	state.PrivacyEpoch++
	if update := h.ApplyEvents(protocol.EventsResult{State: state}); !update.SessionChanged {
		t.Fatalf("a new privacy session was suppressed by the history revision fence: %+v", update)
	}
}

func TestHistoryRequestBelongsToOneModel(t *testing.T) {
	state := protocol.RuntimeState{ServiceInstanceId: "host", PrivacyEpoch: 2}
	var first, second Model
	first.Reset(state, Filter{})
	second.Reset(state, Filter{})
	request := first.Request()
	page := Page{State: state, Rows: []protocol.DesktopEntry{{Id: 1}}}
	if second.Apply(request, page) || second.Count() != 0 {
		t.Fatal("a result from another window changed this history")
	}
	if !first.Apply(request, page) || first.Count() != 1 {
		t.Fatal("the request's own window did not accept the result")
	}
}

func TestHistoryRowsDoNotExposeMutableStorage(t *testing.T) {
	state := protocol.RuntimeState{ServiceInstanceId: "host"}
	ocr := "original"
	var model Model
	model.Reset(state, Filter{})
	page := Page{State: state, Rows: []protocol.DesktopEntry{{
		Id: 1, Tags: []string{"work"}, ContentKinds: []string{"text"}, OcrText: &ocr,
	}}}
	if !model.Apply(model.Request(), page) {
		t.Fatal("initial page was rejected")
	}
	page.Rows[0].Tags[0] = "modified input"
	ocr = "modified input"
	row := model.Row(0)
	row.ContentKinds[0] = "modified output"
	*row.OcrText = "modified output"
	row = model.Row(0)
	if row.Tags[0] != "work" || row.ContentKinds[0] != "text" || *row.OcrText != "original" {
		t.Fatalf("a page or view still owns mutable history values: %+v", row)
	}
}
