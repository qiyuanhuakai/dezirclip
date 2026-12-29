// Package quickpaste owns the short-lived Quick Paste display and its bound results.
package quickpaste

import (
	"context"
	"strings"
	"time"
	"unicode"

	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
)

const PageSize = 50
const MaxVisibleEntries = 1000

// Ticket binds a result to the view that requested it. No response changes its
// original Host, epoch or query in order to become current again.
type Ticket struct {
	Session, Display, Query string
	Sequence                uint64
	State                   protocol.RuntimeState
	Offset                  uint32
}

type Controller struct {
	Session, Display            string
	State                       protocol.RuntimeState
	Visible, Loading, Composing bool
	RawQuery, AppliedQuery      string
	Kind                        string
	Sequence                    uint64
	Entries                     []protocol.EntrySummary
	Selected                    int
	HasMore                     bool
	NextOffset                  uint32
	PendingAction               string
	Error                       string
	ShowNotice                  bool
	queryCancel                 context.CancelFunc
	debounce                    *time.Timer
	debounceUntil               time.Time
	prefetch                    *Ticket
	view                        *View
}

func SameIdentity(a, b protocol.RuntimeState) bool {
	return a.ServiceInstanceId == b.ServiceInstanceId && a.PrivacyEpoch == b.PrivacyEpoch && a.HistoryRevision == b.HistoryRevision
}

func (m *Controller) Show(session, display string, state protocol.RuntimeState) {
	m.Clear()
	m.Session, m.Display, m.State, m.Visible = session, display, state, true
	m.Loading = true
}

func (m *Controller) Clear() {
	m.cancelRead()
	m.RevokeView()
	m.debounceUntil = time.Time{}
	m.Sequence++
	m.Display, m.RawQuery, m.AppliedQuery, m.PendingAction, m.Error = "", "", "", "", ""
	m.Kind = ""
	m.State = protocol.RuntimeState{}
	m.clearResults()
	m.Visible, m.Loading, m.Composing, m.HasMore = false, false, false, false
	m.ShowNotice = false
}

func (m *Controller) clearResults() {
	m.Entries, m.HasMore, m.NextOffset = nil, false, 0
	m.Selected, m.AppliedQuery = 0, ""
}

// Filter invalidates the old selection and outstanding pages just like an
// edit, without changing the text or committing an IME composition.
func (m *Controller) Filter(kind string) bool {
	if !m.Visible || m.PendingAction != "" || m.Kind == kind {
		return false
	}
	m.cancelRead()
	m.RevokeView()
	m.Sequence++
	m.Kind, m.Error, m.Loading = kind, "", true
	m.clearResults()
	m.debounceUntil = time.Time{}
	return true
}

func (m *Controller) Edit(query string, composing bool) bool {
	if m.RawQuery == query && m.Composing == composing {
		return false
	}
	m.cancelRead()
	m.RevokeView()
	m.debounceUntil = time.Now().Add(300 * time.Millisecond)
	m.Sequence++
	m.RawQuery, m.Composing = query, composing
	m.clearResults()
	m.Error = ""
	m.Loading = true
	return true
}

func (m *Controller) Begin(offset uint32) Ticket {
	m.Sequence++
	if offset == 0 {
		m.clearResults()
	}
	m.Loading, m.Error = true, ""
	return Ticket{m.Session, m.Display, m.RawQuery, m.Sequence, m.State, offset}
}

func (m *Controller) Fail(t Ticket, message string) bool {
	if !m.Current(t) {
		return false
	}
	m.Sequence++
	m.clearResults()
	m.Loading, m.Error = false, message
	return true
}

func (m *Controller) Current(t Ticket) bool {
	return m.Visible && m.Session == t.Session && m.Display == t.Display && m.Sequence == t.Sequence && m.RawQuery == t.Query && SameIdentity(m.State, t.State)
}

func (m *Controller) Apply(t Ticket, page protocol.SurfacePage) bool {
	if !m.Current(t) || !SameIdentity(t.State, page.State) || page.State.EventSequence < t.State.EventSequence || len(page.Entries) > PageSize {
		return false
	}
	if t.Offset != uint32(len(m.Entries)) {
		return false
	}
	if page.HasMore && (page.NextOffset == nil || len(page.Entries) == 0 || *page.NextOffset != t.Offset+uint32(len(page.Entries))) {
		return false
	}
	if !page.HasMore && page.NextOffset != nil {
		return false
	}
	seen := make(map[int64]bool, len(m.Entries)+len(page.Entries))
	for _, entry := range m.Entries {
		seen[entry.Id] = true
	}
	for _, entry := range page.Entries {
		if seen[entry.Id] {
			return false
		}
		seen[entry.Id] = true
	}
	if len(m.Entries)+len(page.Entries) > MaxVisibleEntries {
		return false
	}
	m.Entries = append(m.Entries, page.Entries...)
	m.State, m.AppliedQuery, m.Loading = page.State, t.Query, false
	m.HasMore = page.HasMore && len(m.Entries) < MaxVisibleEntries
	m.NextOffset = uint32(len(m.Entries))
	return true
}

func (m *Controller) CanSelect() bool {
	return m.Visible && !m.Loading && !m.Composing && m.RawQuery == m.AppliedQuery && m.PendingAction == "" && m.Selected >= 0 && m.Selected < len(m.Entries)
}

func (m *Controller) Move(delta int) {
	if m.CanSelect() {
		m.Selected = max(0, min(len(m.Entries)-1, m.Selected+delta))
	}
}

// DisplayText is metadata-only and bounds visual work. Protected summaries are
// never replaced with an automatic request for their body or a resource.
func DisplayText(entry protocol.EntrySummary, hidden string) string {
	if entry.PrivacyVisibility != "ordinary" {
		return hidden
	}
	if entry.Preview == nil || strings.TrimSpace(*entry.Preview) == "" {
		return "[" + entry.Kind + "]"
	}
	var out strings.Builder
	count := 0
	for _, r := range *entry.Preview {
		if count == 240 {
			out.WriteRune('…')
			break
		}
		if unicode.IsControl(r) {
			r = ' '
		}
		out.WriteRune(r)
		count++
	}
	return out.String()
}
