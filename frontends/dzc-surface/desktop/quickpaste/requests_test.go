package quickpaste

import (
	"context"
	"testing"
	"time"

	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
)

func TestQuickPasteLatePageCannotChangeReplacementDisplay(t *testing.T) {
	var m Controller
	m.Show("session", "old", state())
	started := make(chan context.Context, 1)
	release := make(chan struct{})
	defer close(release)
	published := make(chan func(), 1)
	if !m.Query(0, func(ctx context.Context, _ protocol.SurfacePageParams) (protocol.SurfacePage, error) {
		started <- ctx
		<-release
		return protocol.SurfacePage{State: state(), Entries: []protocol.EntrySummary{row(1)}}, nil
	}, func(fn func()) { published <- fn }, "failed", func(ReadOutcome) { t.Fatal("late completion was published") }) {
		t.Fatal("page did not start")
	}
	var ctx context.Context
	select {
	case ctx = <-started:
	case <-time.After(time.Second):
		t.Fatal("page did not reach the port")
	}
	m.Show("session", "replacement", state())
	select {
	case <-ctx.Done():
	case <-time.After(time.Second):
		t.Fatal("the original page was not cancelled")
	}
	m.Apply(m.Begin(0), protocol.SurfacePage{State: state(), Entries: []protocol.EntrySummary{row(2)}})
	// Let the old port reply even though it was cancelled.
	release <- struct{}{}
	select {
	case fn := <-published:
		fn()
	case <-time.After(time.Second):
		t.Fatal("the old response was not delivered to the controller")
	}
	view := m.CaptureView("hidden")
	selected, ready := view.SelectedID(&m)
	if !ready || selected != 2 {
		t.Fatal("the old response changed the replacement selection")
	}
}

func TestQuickPasteDelayedEventCannotRewindAcceptedPage(t *testing.T) {
	original := state()
	newest := original
	newest.HistoryRevision += 2
	newest.EventSequence += 2
	var m Controller
	m.Show("session", "display", newest)
	if !m.Apply(m.Begin(0), protocol.SurfacePage{State: newest, Entries: []protocol.EntrySummary{row(1)}}) {
		t.Fatal("initial page failed")
	}
	delayed := original
	delayed.HistoryRevision++
	delayed.EventSequence++
	if m.ObserveEvents("display", original, protocol.EventsResult{State: delayed}) != DisplayUnchanged ||
		m.State != newest || len(m.Entries) != 1 {
		t.Fatal("an older subscription response rewound the loaded page")
	}
	otherEpoch := newest
	otherEpoch.PrivacyEpoch++
	view := m.CaptureView("hidden")
	if m.ObserveEvents("display", delayed, protocol.EventsResult{State: otherEpoch}) != DisplayInvalid ||
		m.Visible || view.Len(&m) != 0 {
		t.Fatal("changed privacy authorization retained the original display")
	}
}
