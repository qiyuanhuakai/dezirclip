// Package tagedit owns authorization and drafts for tag changes.
package tagedit

import (
	"strings"
	"unicode/utf8"

	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
)

type Action string

const (
	Create Action = "create"
	Rename Action = "rename"
	Remove Action = "remove"
)

type Feedback uint8

const (
	NoFeedback Feedback = iota
	NameTooLong
	ReservedTag
	EntryChanged
	WriteFailed
)

type CatalogChange struct {
	Scope         protocol.LibraryStateParams
	Action        Action
	Name, NewName string
}

type CatalogForm struct {
	scope    protocol.LibraryStateParams
	action   Action
	original string
	pending  *CatalogChange
	feedback Feedback
	Value    string
}

func NewCatalogForm(state protocol.RuntimeState, action Action, selected string) *CatalogForm {
	scope := scopeOf(state)
	if scope.ServiceInstanceId == "" {
		return nil
	}
	form := &CatalogForm{scope: scope, action: action, original: selected}
	switch action {
	case Create:
	case Rename, Remove:
		if selected == "" || IsReserved(selected) {
			return nil
		}
		if action == Rename {
			form.Value = selected
		}
	default:
		return nil
	}
	return form
}

func IsReserved(name string) bool {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "sensitive", "password", "密码":
		return true
	}
	return false
}

func (f *CatalogForm) Action() Action     { return f.action }
func (f *CatalogForm) Original() string   { return f.original }
func (f *CatalogForm) Feedback() Feedback { return f.feedback }

func (f *CatalogForm) BoundTo(state protocol.RuntimeState, selected string) bool {
	return f.scope == scopeOf(state) && (f.action == Create || selected == f.original)
}

func (f *CatalogForm) CanSubmit() bool {
	return f.pending == nil && (f.action == Remove || strings.TrimSpace(f.Value) != "")
}

// Begin returns either a Host change or the existing tag selected by a duplicate creation.
func (f *CatalogForm) Begin(state protocol.RuntimeState, selected string, names []string) (*CatalogChange, string) {
	if !f.BoundTo(state, selected) || !f.CanSubmit() {
		return nil, ""
	}
	value := strings.TrimSpace(f.Value)
	if f.action != Remove && utf8.RuneCountInString(value) > 80 {
		f.feedback = NameTooLong
		return nil, ""
	}
	if f.action == Rename && IsReserved(value) {
		f.feedback = ReservedTag
		return nil, ""
	}
	change := CatalogChange{Scope: f.scope, Action: f.action, Name: f.original}
	switch f.action {
	case Create:
		for _, existing := range names {
			if strings.EqualFold(value, existing) {
				return nil, existing
			}
		}
		change.Name = value
	case Rename:
		change.NewName = value
	}
	f.pending, f.feedback = &change, NoFeedback
	return f.pending, ""
}

func (f *CatalogForm) Finish(change *CatalogChange, state protocol.RuntimeState, selected string, err error) bool {
	if change == nil || f.pending != change {
		return false
	}
	f.pending = nil
	if !f.BoundTo(state, selected) {
		return false
	}
	if err != nil {
		f.feedback = WriteFailed
		return false
	}
	return true
}

func scopeOf(state protocol.RuntimeState) protocol.LibraryStateParams {
	return protocol.LibraryStateParams{ServiceInstanceId: state.ServiceInstanceId, ExpectedEpoch: state.PrivacyEpoch}
}
