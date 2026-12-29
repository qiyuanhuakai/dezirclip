package quickpaste

import (
	"context"
	"time"

	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
)

type ReadPage func(context.Context, protocol.SurfacePageParams) (protocol.SurfacePage, error)

type ReadOutcome uint8

const (
	PageApplied ReadOutcome = iota
	PageFailed
	PageRejected
)

func (t Ticket) params() protocol.SurfacePageParams {
	params := protocol.SurfacePageParams{
		ServiceInstanceId: t.State.ServiceInstanceId, ExpectedEpoch: t.State.PrivacyEpoch,
		ExpectedHistoryRevision: t.State.HistoryRevision, Limit: PageSize, Offset: t.Offset,
	}
	if t.Query != "" {
		mode := protocol.SearchModeFuzzy
		params.Query, params.Mode = &t.Query, &mode
	}
	return params
}

// Query runs the page port off the owning thread. post serializes its result
// with the consumer's other controller calls.
func (m *Controller) Query(offset uint32, read ReadPage, post func(func()), failure string, finish func(ReadOutcome)) bool {
	if !m.Visible || m.Composing || (offset != 0 && (!m.CanSelect() || !m.HasMore || m.NextOffset != offset)) {
		return false
	}
	m.cancelRead()
	m.RevokeView()
	ticket := m.Begin(offset)
	params := ticket.params()
	if kind := m.Kind; kind != "" {
		params.Kind = &kind
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	m.queryCancel = cancel
	go func() {
		defer cancel()
		page, err := read(ctx, params)
		cancelled := ctx.Err() == context.Canceled
		post(func() {
			if !m.Current(ticket) || cancelled {
				return
			}
			m.queryCancel = nil
			m.RevokeView()
			switch {
			case err != nil:
				m.Fail(ticket, failure)
				finish(PageFailed)
			case m.Apply(ticket, page):
				finish(PageApplied)
			default:
				finish(PageRejected)
			}
		})
	}()
	return true
}

func (m *Controller) cancelRead() {
	m.prefetch = nil
	if m.queryCancel != nil {
		m.queryCancel()
		m.queryCancel = nil
	}
	if m.debounce != nil {
		m.debounce.Stop()
		m.debounce = nil
	}
}

func (m *Controller) QueueFirstPage(post func(func()), read func(uint32)) {
	if !m.Visible || m.Composing {
		return
	}
	remaining := time.Until(m.debounceUntil)
	if remaining <= 0 {
		read(0)
		return
	}
	m.RevokeView()
	ticket := m.Begin(0)
	m.debounce = time.AfterFunc(remaining, func() {
		post(func() {
			if m.Current(ticket) && !m.Composing {
				read(0)
			}
		})
	})
}

// NearEnd defers one prefetch until after the renderer has consumed its frame.
func (m *Controller) NearEnd(last int, post func(func()), read func(uint32)) {
	if m.prefetch != nil || !m.CanSelect() || !m.HasMore || m.Error != "" || last < 0 || last < len(m.Entries)-3 {
		return
	}
	ticket := Ticket{Session: m.Session, Display: m.Display, Query: m.RawQuery,
		Sequence: m.Sequence, State: m.State, Offset: m.NextOffset}
	m.prefetch = &ticket
	post(func() {
		if m.prefetch != &ticket {
			return
		}
		m.prefetch = nil
		if m.Current(ticket) && m.CanSelect() && m.HasMore && m.Error == "" && m.NextOffset == ticket.Offset {
			read(ticket.Offset)
		}
	})
}

type DisplayUpdate uint8

const (
	DisplayUnchanged DisplayUpdate = iota
	DisplayReload
	DisplayInvalid
)

// ObserveEvents validates the subscription and prevents a delayed event from
// moving the display behind an already accepted snapshot.
func (m *Controller) ObserveEvents(display string, previous protocol.RuntimeState, events protocol.EventsResult) DisplayUpdate {
	if !m.Visible || m.Display != display {
		return DisplayUnchanged
	}
	next := events.State
	if events.ResyncRequired || next.ServiceInstanceId != m.State.ServiceInstanceId ||
		next.PrivacyEpoch != m.State.PrivacyEpoch || next.HistoryRevision < previous.HistoryRevision ||
		next.EventSequence < previous.EventSequence {
		m.Clear()
		return DisplayInvalid
	}
	if next.HistoryRevision <= m.State.HistoryRevision {
		return DisplayUnchanged
	}
	m.cancelRead()
	m.RevokeView()
	m.State = next
	m.Begin(0)
	return DisplayReload
}

type Selection struct {
	Session, Display, ActionID string
	EntryID                    int64
	State                      protocol.RuntimeState
}

func (m *Controller) BeginSelection(view *View, input, action string) (Selection, bool) {
	if input != m.RawQuery {
		return Selection{}, false
	}
	id, ok := view.SelectedID(m)
	if !ok {
		return Selection{}, false
	}
	return m.beginAction(action, id)
}

func (m *Controller) BeginDismiss(action string) (Selection, bool) {
	return m.beginAction(action, 0)
}

func (m *Controller) beginAction(action string, id int64) (Selection, bool) {
	if !m.Visible || m.PendingAction != "" || action == "" {
		return Selection{}, false
	}
	m.RevokeView()
	m.PendingAction = action
	return Selection{Session: m.Session, Display: m.Display, ActionID: action, EntryID: id, State: m.State}, true
}

func (m *Controller) IsCurrentAction(display, action string) bool {
	return m.Visible && m.Display == display && action != "" && m.PendingAction == action
}

func (m *Controller) RejectAction(display, action, message string) bool {
	if !m.IsCurrentAction(display, action) {
		return false
	}
	m.RevokeView()
	m.PendingAction = ""
	m.Error = message
	return true
}
