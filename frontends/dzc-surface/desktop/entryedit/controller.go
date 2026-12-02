// Package entryedit owns the lifetime and authorization of one desktop draft.
package entryedit

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
)

type Phase uint8

const (
	Closed Phase = iota
	Loading
	Ready
	LoadFailed
)

type Feedback uint8

const (
	NoFeedback Feedback = iota
	TooLarge
	Conflict
	SaveFailed
	ReadFailed
)

var (
	ErrTooLarge = errors.New("entry text is too large")
	ErrConflict = errors.New("entry changed during editing")
)

type Draft struct {
	Kind, Text string
	Confirmed  bool
}

type Snapshot struct {
	Phase    Phase
	Draft    Draft
	Feedback Feedback
	Saving   bool
}

// Loaded carries only the initial editable text and a write bound to the
// original content, Host and privacy epoch.
type Loaded struct {
	Text  string
	Write func(context.Context, string, bool) error
}

type Ports struct {
	Read func(context.Context, protocol.DesktopEntryParams, int64, string) (Loaded, error)
	Add  func(context.Context, protocol.LibraryStateParams, string, string, string, bool) error
	Fits func(text string, editing bool) bool
}

// Controller is called on the consumer's serial executor. Read and save work
// runs off that executor. The consumer posts each completion back to it.
type Controller struct {
	ctx     context.Context
	cancel  context.CancelFunc
	ports   Ports
	scope   protocol.LibraryStateParams
	row     protocol.DesktopEntryParams
	stamp   int64
	tag     string
	state   Snapshot
	write   func(context.Context, string, bool) error
	reading bool
}

func NewAddition(parent context.Context, authority protocol.RuntimeState, tag string, ports Ports) *Controller {
	ctx, cancel := context.WithCancel(parent)
	return &Controller{
		ctx: ctx, cancel: cancel, ports: ports, tag: tag,
		scope: protocol.LibraryStateParams{ServiceInstanceId: authority.ServiceInstanceId, ExpectedEpoch: authority.PrivacyEpoch},
		state: Snapshot{Phase: Ready, Draft: Draft{Kind: "text"}},
	}
}

func NewEdit(parent context.Context, authority protocol.RuntimeState, entry protocol.DesktopEntry, reveal bool, ports Ports) *Controller {
	e := NewAddition(parent, authority, "", ports)
	e.row = protocol.DesktopEntryParams{
		Id: entry.Id, ServiceInstanceId: authority.ServiceInstanceId, ExpectedEpoch: authority.PrivacyEpoch, Reveal: reveal,
	}
	e.stamp = entry.Timestamp
	e.state = Snapshot{Phase: Loading, Draft: Draft{Kind: entry.ContentType}}
	if entry.Id == 0 || authority.ServiceInstanceId == "" || !SupportsKind(entry.ContentType) {
		e.state = Snapshot{Phase: LoadFailed, Feedback: ReadFailed}
	}
	return e
}

func SupportsKind(kind string) bool { return kind == "text" || kind == "code" }

func (e *Controller) State() Snapshot {
	if e.ctx.Err() != nil {
		return Snapshot{}
	}
	return e.state
}

func (e *Controller) Editing() bool   { return e.row.Id != 0 }
func (e *Controller) Tagged() bool    { return e.tag != "" }
func (e *Controller) Protected() bool { return e.row.Reveal }

func (e *Controller) BoundTo(authority protocol.RuntimeState) bool {
	return e.ctx.Err() == nil && e.scope.ServiceInstanceId != "" && e.scope.ServiceInstanceId == authority.ServiceInstanceId &&
		e.scope.ExpectedEpoch == authority.PrivacyEpoch
}

func (e *Controller) Load(post func(func())) {
	if e.ctx.Err() != nil || e.state.Phase != Loading || e.reading {
		return
	}
	e.reading = true
	target, stamp, kind := e.row, e.stamp, e.state.Draft.Kind
	go func() {
		ctx, cancel := context.WithTimeout(e.ctx, 5*time.Second)
		defer cancel()
		loaded, err := e.ports.Read(ctx, target, stamp, kind)
		if e.ctx.Err() != nil {
			return
		}
		post(func() {
			if e.ctx.Err() != nil || e.state.Phase != Loading {
				return
			}
			e.reading = false
			if err != nil || loaded.Write == nil {
				e.state.Phase, e.state.Feedback = LoadFailed, ReadFailed
				if errors.Is(err, ErrTooLarge) {
					e.state.Feedback = TooLarge
				}
				return
			}
			e.write = loaded.Write
			e.state.Phase, e.state.Draft.Text = Ready, loaded.Text
		})
	}()
}

func (e *Controller) SetDraft(draft Draft) {
	if e.state.Phase != Ready || e.state.Saving || e.ctx.Err() != nil {
		return
	}
	if e.Editing() || !SupportsKind(draft.Kind) {
		draft.Kind = e.state.Draft.Kind
	}
	if draft.Text != e.state.Draft.Text && e.state.Feedback != Conflict {
		e.state.Feedback = NoFeedback
	}
	e.state.Draft = draft
}

func (e *Controller) CanSave(private bool) bool {
	return e.state.Phase == Ready && !e.state.Saving && e.ctx.Err() == nil &&
		e.scope.ServiceInstanceId != "" && (!e.Editing() || e.write != nil) &&
		e.state.Feedback != Conflict && strings.TrimSpace(e.state.Draft.Text) != "" &&
		(!private || e.state.Draft.Confirmed)
}

// Save starts a single mutation against the original version. Posting the
// result releases the consumer's pending operation even if the draft was closed.
func (e *Controller) Save(private bool, post func(func() bool)) bool {
	if !e.CanSave(private) {
		return false
	}
	draft, editing := e.state.Draft, e.Editing()
	if !e.ports.Fits(draft.Text, editing) {
		e.state.Feedback = TooLarge
		return false
	}
	e.state.Saving, e.state.Feedback = true, NoFeedback
	persist, scope, tag := e.write, e.scope, e.tag
	confirmed := private && draft.Confirmed
	go func() {
		ctx, cancel := context.WithTimeout(e.ctx, 6*time.Second)
		defer cancel()
		var err error
		if editing {
			err = persist(ctx, draft.Text, confirmed)
		} else {
			err = e.ports.Add(ctx, scope, draft.Kind, draft.Text, tag, confirmed)
		}
		post(func() bool {
			if e.ctx.Err() != nil || !e.state.Saving {
				return false
			}
			e.state.Saving = false
			if err == nil {
				e.Close()
				return true
			}
			e.state.Feedback = SaveFailed
			if errors.Is(err, ErrConflict) {
				e.state.Feedback = Conflict
			}
			return false
		})
	}()
	return true
}

func (e *Controller) Close() {
	e.cancel()
	e.state, e.write, e.reading = Snapshot{}, nil, false
}
