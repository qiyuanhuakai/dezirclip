package history

import (
	"slices"

	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
)

// EventUpdate describes the history effects the presentation must apply to its
// own media, protected previews and scroll state.
type EventUpdate struct {
	SessionChanged, HistoryChanged, RetainedRange bool
	PreviousGeneration                            uint64
	Affected, Removed                             map[int64]struct{}
}

// ApplyEvents reconciles a Host event batch with the displayed history. A new
// service or privacy epoch requires the caller to reauthorize its presentation.
func (h *Model) ApplyEvents(events protocol.EventsResult) EventUpdate {
	current, next := h.state, events.State
	if current.ServiceInstanceId != next.ServiceInstanceId || current.PrivacyEpoch != next.PrivacyEpoch {
		return EventUpdate{SessionChanged: true}
	}
	if events.ResyncRequired {
		// An independent page read may already have reached a newer revision.
		// Retire the range without moving its revision or event cursor backward.
		next.HistoryRevision = max(current.HistoryRevision, next.HistoryRevision)
		next.EventSequence = max(current.EventSequence, next.EventSequence)
		update := EventUpdate{HistoryChanged: true, PreviousGeneration: h.generation}
		h.Reset(next, h.filter)
		return update
	}
	if next.HistoryRevision <= current.HistoryRevision {
		return EventUpdate{}
	}
	affected, canReflow := refreshEntries(current, events)
	update := EventUpdate{HistoryChanged: true, RetainedRange: canReflow, PreviousGeneration: h.generation,
		Affected: affected, Removed: deletionEntries(current.HistoryRevision, events.Events)}
	if canReflow {
		h.applyPinEvents(events.Events)
		h.Reflow(next, affected)
	} else {
		h.Reset(next, h.filter)
	}
	return update
}

// Keep the previous range visible only when the event stream accounts for
// the new revision. A reset or a privacy change must retire the whole range.
func refreshEntries(current protocol.RuntimeState, result protocol.EventsResult) (map[int64]struct{}, bool) {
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
func deletionEntries(previous uint64, events []protocol.Event) map[int64]struct{} {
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

func (h *Model) applyPinEvents(events []protocol.Event) {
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
