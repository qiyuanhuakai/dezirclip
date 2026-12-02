package quickpaste

import (
	"testing"

	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
)

func TestScrollPrefetchIsBoundedAndPreservesSelection(t *testing.T) {
	m := Controller{Visible: true, Session: "session", Display: "display", Selected: 47,
		HasMore: true, NextOffset: 50, Entries: make([]protocol.EntrySummary, 50)}
	for i := range m.Entries {
		m.Entries[i].Id = int64(i + 1)
	}
	var queued []func()
	post := func(fn func()) { queued = append(queued, fn) }
	var request Ticket
	reads := 0
	read := func(offset uint32) { reads++; request = m.Begin(offset) }
	for _, last := range []int{-1, 5, 46} {
		m.NearEnd(last, post, read)
	}
	if len(queued) != 0 {
		t.Fatal("prefetched before nearing the end")
	}
	for range 5 {
		m.NearEnd(47, post, read)
	}
	if len(queued) != 1 || reads != 0 || m.Loading {
		t.Fatal("render mutated the list or queued duplicate reads")
	}
	queued[0]()
	if reads != 1 || request.Offset != 50 || len(m.Entries) != 50 || m.Selected != 47 {
		t.Fatal("append lost position or selection")
	}
	m.NearEnd(49, post, read)
	if len(queued) != 1 {
		t.Fatal("duplicated in-flight request")
	}
	if !m.Apply(request, protocol.SurfacePage{State: m.State, Entries: []protocol.EntrySummary{{Id: 51}}}) {
		t.Fatal("append rejected")
	}
	m.NearEnd(50, post, read)
	if len(queued) != 1 || m.Selected != 47 {
		t.Fatal("requested past EOF or changed selection")
	}
}

func TestQueuedPrefetchCannotSurviveViewChanges(t *testing.T) {
	for name, change := range map[string]func(*Controller){
		"query":       func(m *Controller) { m.Edit("new", false) },
		"hidden":      func(m *Controller) { m.Clear() },
		"epoch":       func(m *Controller) { m.State.PrivacyEpoch++ },
		"history":     func(m *Controller) { m.State.HistoryRevision++ },
		"paste":       func(m *Controller) { m.PendingAction = "paste" },
		"composition": func(m *Controller) { m.Composing = true },
		"failure":     func(m *Controller) { m.Error = "read failed" },
	} {
		t.Run(name, func(t *testing.T) {
			m := Controller{Visible: true, HasMore: true, NextOffset: 1, Entries: []protocol.EntrySummary{{Id: 1}}}
			var queued func()
			m.NearEnd(0, func(fn func()) { queued = fn }, func(uint32) { t.Fatal("stale append executed") })
			if queued == nil {
				t.Fatal("expected queued append")
			}
			change(&m)
			queued()
			if m.prefetch != nil {
				t.Fatal("cancelled append kept its queue slot")
			}
		})
	}
}

func TestQuickPasteDropsAbandonedPrefetchAtNextDisplay(t *testing.T) {
	var m Controller
	offerPage := func(display string) {
		m.Show("session", display, state())
		next := uint32(1)
		if !m.Apply(m.Begin(0), protocol.SurfacePage{
			State: state(), Entries: []protocol.EntrySummary{row(1)}, HasMore: true, NextOffset: &next,
		}) {
			t.Fatal("did not accept initial page")
		}
	}
	offerPage("old")
	var stale, current func()
	m.NearEnd(0, func(fn func()) { stale = fn }, func(uint32) { t.Fatal("old display appended") })
	offerPage("new")
	reads := 0
	m.NearEnd(0, func(fn func()) { current = fn }, func(uint32) { reads++ })
	if stale == nil || current == nil {
		t.Fatal("an unprocessed callback blocked the next display")
	}
	stale()
	current()
	if reads != 1 {
		t.Fatal("the old callback consumed the new display's prefetch")
	}
}
