package history

import (
	"context"
	"errors"
	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
	"slices"
)

type Filter struct {
	Query, Kind, Tag, Sort string
}

type Request struct {
	owner        *Model
	generation   uint64
	readSequence uint64
	state        protocol.RuntimeState
	filter       Filter
	offset       uint32
	refreshLimit int
}

type Page struct {
	State protocol.RuntimeState
	Rows  []protocol.DesktopEntry
	More  bool
	Total uint64
}

// PageSize is the native history page size, excluding the lookahead row.
const PageSize = 40

var ErrInconsistentRange = errors.New("history pages belong to different revisions")

func (r Request) State() protocol.RuntimeState { return r.state }
func (r Request) Filter() Filter               { return r.filter }
func (r Request) Offset() uint32               { return r.offset }
func (r Request) ReplacesRange() bool          { return r.refreshLimit > 0 }

func (h *Model) State() protocol.RuntimeState { return h.state }
func (h *Model) Filter() Filter               { return h.filter }
func (h *Model) Generation() uint64           { return h.generation }
func (h *Model) Count() int                   { return len(h.rows) }
func (h *Model) HasMore() bool                { return h.more }
func (h *Model) Total() uint64                { return h.total }
func (h *Model) SelectedIndex() int           { return h.selected }

func (h *Model) IDAt(index int) int64 { return h.rows[index].Id }

// Row returns a detached value. Copy only the entry requested by the view.
func (h *Model) Row(index int) protocol.DesktopEntry { return cloneRow(h.rows[index]) }

func cloneRow(row protocol.DesktopEntry) protocol.DesktopEntry {
	row.Tags = slices.Clone(row.Tags)
	row.ContentKinds = slices.Clone(row.ContentKinds)
	cloneText := func(text *string) *string {
		if text == nil {
			return nil
		}
		value := *text
		return &value
	}
	row.HtmlContent = cloneText(row.HtmlContent)
	row.OcrText = cloneText(row.OcrText)
	row.OcrStatus = cloneText(row.OcrStatus)
	return row
}

func (h *Model) SelectIndex(index int) {
	if index < 0 || index >= len(h.rows) {
		h.selected = -1
		return
	}
	h.selected = index
}

func (h *Model) MoveSelection(delta int) {
	if len(h.rows) != 0 {
		h.SelectIndex(max(0, min(len(h.rows)-1, h.selected+delta)))
	}
}

// Model is owned by one serial executor and holds the rows for one live main-window presentation. A
// generation change retires pending reads, including a search that comes
// back to the same query after the user has already dismissed it.
type Model struct {
	state        protocol.RuntimeState
	generation   uint64
	readSequence uint64
	filter       Filter
	rows         []protocol.DesktopEntry
	selected     int
	more         bool
	total        uint64
	refreshLimit int
}

func (h *Model) Clear() {
	h.generation++
	clear(h.rows)
	h.rows = nil
	h.selected = -1
	h.more = false
	h.total = 0
	h.refreshLimit = 0
}

func (h *Model) Reset(state protocol.RuntimeState, filter Filter) {
	h.Clear()
	h.state, h.filter = state, filter
}

// Keep the previous range visible only when the event stream accounts for
// the new revision. A reset or a privacy change must retire the whole range.
func RefreshEntries(current protocol.RuntimeState, result protocol.EventsResult) (map[int64]struct{}, bool) {
	next := result.State
	if result.ResyncRequired || next.ServiceInstanceId != current.ServiceInstanceId || next.PrivacyEpoch != current.PrivacyEpoch {
		return nil, false
	}
	affected := make(map[int64]struct{})
	coveredRevision := current.HistoryRevision
	for _, event := range result.Events {
		switch event.Event {
		case protocol.EventKindHistoryReset, protocol.EventKindPrivacyStateChanged:
			return nil, false
		case protocol.EventKindEntryAdded, protocol.EventKindEntryDeleted, protocol.EventKindEntryUpdated:
			if event.State.HistoryRevision <= current.HistoryRevision {
				continue
			}
			if event.Data.EntryId == nil || *event.Data.EntryId == 0 || event.State.HistoryRevision > coveredRevision+1 ||
				event.State.PrivacyEpoch != current.PrivacyEpoch ||
				event.State.ServiceInstanceId != current.ServiceInstanceId {
				return nil, false
			}
			coveredRevision = max(coveredRevision, event.State.HistoryRevision)
			if event.Event == protocol.EventKindEntryUpdated && event.Data.Status != nil {
				switch *event.Data.Status {
				case "usage_changed", "pin_set", "pin_cleared":
					continue
				}
			}
			affected[*event.Data.EntryId] = struct{}{}
		}
	}
	if coveredRevision != next.HistoryRevision {
		return nil, false
	}
	return affected, true
}

// Deleting one entry can advance the database revision once for the row
// and again for each tag association. The service emits one deletion event.
func DeletionEntries(previous uint64, events []protocol.Event) map[int64]struct{} {
	removed := make(map[int64]struct{})
	for _, event := range events {
		if event.Event == protocol.EventKindHistoryReset || event.Event == protocol.EventKindPrivacyStateChanged {
			return nil
		}
		if event.State.HistoryRevision <= previous {
			continue
		}
		switch event.Event {
		case protocol.EventKindEntryDeleted:
			if event.Data.EntryId == nil || *event.Data.EntryId == 0 {
				return nil
			}
			removed[*event.Data.EntryId] = struct{}{}
		case protocol.EventKindEntryAdded, protocol.EventKindEntryUpdated:
			return nil
		}
	}
	return removed
}

func (h *Model) ApplyPinEvents(events []protocol.Event) {
	for _, event := range events {
		if event.Event != protocol.EventKindEntryUpdated || event.State.HistoryRevision <= h.state.HistoryRevision ||
			event.Data.EntryId == nil || event.Data.Status == nil {
			continue
		}
		status := *event.Data.Status
		if status != "pin_set" && status != "pin_cleared" {
			continue
		}
		index := slices.IndexFunc(h.rows, func(row protocol.DesktopEntry) bool { return row.Id == *event.Data.EntryId })
		if index >= 0 {
			h.rows[index].IsPinned = status == "pin_set"
		}
	}
}

func (h *Model) Reflow(state protocol.RuntimeState, affected map[int64]struct{}) {
	selected := h.SelectedID()
	h.refreshLimit = max(PageSize, h.refreshLimit, len(h.rows))
	h.generation++
	h.state, h.more = state, false
	h.rows = slices.DeleteFunc(h.rows, func(row protocol.DesktopEntry) bool {
		_, changed := affected[row.Id]
		return changed
	})
	h.SelectID(selected)
}

func (h *Model) SelectedID() int64 {
	if h.selected < 0 || h.selected >= len(h.rows) {
		return 0
	}
	return h.rows[h.selected].Id
}

func (h *Model) SelectID(id int64) {
	h.selected = -1
	if id != 0 {
		h.selected = slices.IndexFunc(h.rows, func(row protocol.DesktopEntry) bool { return row.Id == id })
	}
}

func (h *Model) nextOffset() uint32 {
	if h.refreshLimit > 0 {
		return 0
	}
	return uint32(len(h.rows))
}

// ReadPage obtains one bounded, authenticated page.
type ReadPage func(context.Context, Request) (Page, error)

// ReadRange collects a replacement for the loaded range before publishing any rows.
// Mixing page offsets from different revisions can skip or duplicate entries.
func ReadRange(ctx context.Context, request Request, read ReadPage) (Page, error) {
	page, err := read(ctx, request)
	if err != nil || request.refreshLimit == 0 {
		return page, err
	}
	for page.More && len(page.Rows) < request.refreshLimit {
		request.offset = uint32(len(page.Rows))
		next, err := read(ctx, request)
		if err != nil {
			return Page{}, err
		}
		if next.State.ServiceInstanceId != page.State.ServiceInstanceId || next.State.PrivacyEpoch != page.State.PrivacyEpoch ||
			next.State.HistoryRevision != page.State.HistoryRevision || len(next.Rows) == 0 && next.More {
			return Page{}, ErrInconsistentRange
		}
		page.State.EventSequence = max(page.State.EventSequence, next.State.EventSequence)
		page.Rows = append(page.Rows, next.Rows...)
		page.More, page.Total = next.More, next.Total
	}
	return page, nil
}

// InvalidateRead retires the current request without changing the visible rows.
func (h *Model) InvalidateRead() { h.readSequence++ }

func (h *Model) Request() Request {
	return Request{
		owner: h, generation: h.generation, readSequence: h.readSequence, state: h.state, filter: h.filter, offset: h.nextOffset(), refreshLimit: h.refreshLimit,
	}
}

func (h *Model) Accepts(request Request) bool {
	return request.owner == h && request.generation == h.generation && request.readSequence == h.readSequence &&
		request.refreshLimit == h.refreshLimit && request.offset == h.nextOffset()
}

func (h *Model) Apply(request Request, page Page) bool {
	if !h.Accepts(request) || page.State.ServiceInstanceId != h.state.ServiceInstanceId ||
		page.State.PrivacyEpoch != h.state.PrivacyEpoch || page.State.HistoryRevision < h.state.HistoryRevision {
		return false
	}
	// Appending a page from a newer revision can skip or duplicate rows
	// because the service's offsets have moved.
	if request.offset > 0 && page.State.HistoryRevision != h.state.HistoryRevision {
		return false
	}
	page.State.EventSequence = max(page.State.EventSequence, h.state.EventSequence)
	h.state, h.more, h.total = page.State, page.More, page.Total
	if request.refreshLimit > 0 {
		selected := h.SelectedID()
		clear(h.rows)
		h.rows, h.refreshLimit = nil, 0
		h.appendRows(page.Rows)
		h.SelectID(selected)
	} else {
		h.appendRows(page.Rows)
	}
	return true
}

func (h *Model) appendRows(rows []protocol.DesktopEntry) {
	h.rows = slices.Grow(h.rows, len(rows))
	for _, row := range rows {
		h.rows = append(h.rows, cloneRow(row))
	}
}
