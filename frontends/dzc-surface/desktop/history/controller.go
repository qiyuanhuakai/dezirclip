package history

import (
	"context"
	"strings"
	"sync/atomic"
	"time"

	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
)

type ReadOutcome uint8

const (
	ReadSuperseded ReadOutcome = iota
	ReadDeferred
	ReadCommitted
	ReadFailed
)

type FilterChange uint8

const (
	FilterUnchanged FilterChange = iota
	FilterReadNow
	FilterDebounce
)

// Controller owns query and page work for one history presentation. Its mutable
// state belongs to the caller's serial executor, never to an I/O worker.
type Controller struct {
	Model
	action                    *atomic.Bool
	clearConfirmation         *ClearConfirmation
	cancelRead                context.CancelFunc
	searchTimer               *time.Timer
	searchSequence            uint64
	reading, failed, deferred bool
}

func (h *Controller) Reading() bool  { return h.reading }
func (h *Controller) Failed() bool   { return h.failed }
func (h *Controller) Deferred() bool { return h.deferred }

// Retire releases presentation work. The window's event connection and paste
// target remain owned by its runtime.
func (h *Controller) Retire() {
	h.CancelPending()
	h.Reset(protocol.RuntimeState{}, Filter{})
	h.action = nil
	h.reading, h.failed, h.deferred = false, false, false
}

func (h *Controller) Clear() {
	h.invalidateAction()
	h.Model.Clear()
}

func (h *Controller) Reset(state protocol.RuntimeState, filter Filter) {
	h.invalidateAction()
	h.clearConfirmation = nil
	h.Model.Reset(state, filter)
}

func (h *Controller) ApplyEvents(events protocol.EventsResult) EventUpdate {
	update := h.Model.ApplyEvents(events)
	if update.SessionChanged {
		h.clearConfirmation = nil
	}
	if update.SessionChanged || update.HistoryChanged {
		h.invalidateAction()
	}
	return update
}

func (h *Controller) StartLoading() {
	h.reading, h.failed = true, false
}

func (h *Controller) cancelSearch() {
	if h.searchTimer != nil {
		h.searchTimer.Stop()
		h.searchTimer = nil
		h.searchSequence++
	}
}

func (h *Controller) CancelPending() {
	h.cancelSearch()
	if h.cancelRead != nil {
		h.InvalidateRead()
		h.cancelRead()
		h.cancelRead = nil
	}
}

// RefreshAfterEvent leaves a visible search's existing quiet period intact.
// A covered presentation records a pending refresh as soon as it is invalidated.
func (h *Controller) RefreshAfterEvent(covered bool) bool {
	return covered || h.searchTimer == nil
}

func (h *Controller) ChangeFilter(filter Filter, queryText string, composing, tagPane bool) FilterChange {
	if h.State().ServiceInstanceId == "" || composing || filter == h.Filter() {
		return FilterUnchanged
	}
	previous := h.Filter()
	h.CancelPending()
	h.Reset(h.State(), filter)
	if previous.Kind != filter.Kind || strings.TrimSpace(queryText) == "" ||
		tagPane && (previous.Sort != filter.Sort || previous.Tag != filter.Tag) {
		return FilterReadNow
	}
	h.StartLoading()
	return FilterDebounce
}

// DebounceSearch posts its callback through dispatch. The callback and every
// controller call must run on the same serial executor.
func (h *Controller) DebounceSearch(dispatch func(func()), load func()) {
	h.cancelSearch()
	sequence := h.searchSequence
	// Coalesce keystrokes, but avoid adding a third of a second to every
	// local search. IME preedit never reaches this timer.
	h.searchTimer = time.AfterFunc(130*time.Millisecond, func() {
		dispatch(func() {
			if h.searchTimer != nil && h.searchSequence == sequence {
				h.searchTimer = nil
				load()
			}
		})
	})
}

// BeginRead retires the previous request before issuing a request for this
// presentation. No request is needed while covered or without a selected tag.
func (h *Controller) BeginRead(session context.Context, covered bool) (context.Context, Request, bool) {
	if session == nil || session.Err() != nil || h.State().ServiceInstanceId == "" {
		return nil, Request{}, false
	}
	h.CancelPending()
	h.deferred = covered
	filter := h.Filter()
	if covered || filter.Sort != "" && filter.Tag == "" {
		h.reading, h.failed = false, false
		return nil, Request{}, false
	}
	read, cancel := context.WithTimeout(session, 4*time.Second)
	h.cancelRead = cancel
	h.StartLoading()
	return read, h.Request(), true
}

// Finish accepts only the current read and records a covered failure for the
// return to history. A failed range replacement cannot leave stale rows visible.
func (h *Controller) Finish(request Request, page Page, err error, covered bool) ReadOutcome {
	if h.cancelRead == nil || !h.Accepts(request) {
		return ReadSuperseded
	}
	h.cancelRead()
	h.cancelRead = nil
	h.reading = false
	applied := err == nil && h.Apply(request, page)
	h.InvalidateRead()
	if applied {
		return ReadCommitted
	}
	if request.ReplacesRange() {
		h.Clear()
	}
	if covered {
		h.deferred = true
		return ReadDeferred
	}
	h.failed = true
	return ReadFailed
}
