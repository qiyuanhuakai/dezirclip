package tagedit

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
)

var errEntryChanged = errors.New("entry tags changed during editing")

type EntryForm struct {
	scope    protocol.LibraryStateParams
	entry    int64
	original []string
	tags     []string
	pending  *EntryChange
	feedback Feedback
	Name     string
}

type EntryChange struct {
	target   protocol.DesktopEntryParams
	original []string
	tags     []string
}

func NewEntryForm(state protocol.RuntimeState, row protocol.DesktopEntry) *EntryForm {
	return &EntryForm{scope: scopeOf(state), entry: row.Id, original: slices.Clone(row.Tags), tags: slices.Clone(row.Tags)}
}

func (f *EntryForm) ID() int64 { return f.entry }

func (f *EntryForm) Tags() []string     { return slices.Clone(f.tags) }
func (f *EntryForm) Feedback() Feedback { return f.feedback }

func (f *EntryForm) BoundTo(state protocol.RuntimeState) bool {
	return f.entry != 0 && f.scope.ServiceInstanceId != "" && f.scope == scopeOf(state)
}

func (f *EntryForm) Add() {
	if f.pending != nil {
		return
	}
	name := strings.TrimSpace(f.Name)
	if name != "" && !slices.Contains(f.tags, name) {
		f.tags = append(f.tags, name)
	}
	f.Name = ""
}

func (f *EntryForm) Remove(name string) {
	if f.pending == nil {
		f.tags = slices.DeleteFunc(f.tags, func(tag string) bool { return tag == name })
	}
}

// Begin includes the final typed name and reports whether there is nothing to save.
func (f *EntryForm) Begin(state protocol.RuntimeState) (*EntryChange, bool) {
	if !f.BoundTo(state) || f.pending != nil {
		return nil, false
	}
	f.Add()
	if slices.Equal(f.original, f.tags) {
		return nil, true
	}
	f.pending = &EntryChange{
		target:   protocol.DesktopEntryParams{Id: f.entry, ServiceInstanceId: f.scope.ServiceInstanceId, ExpectedEpoch: f.scope.ExpectedEpoch},
		original: slices.Clone(f.original),
		tags:     append([]string{}, f.tags...),
	}
	f.feedback = NoFeedback
	return f.pending, false
}

func (c *EntryChange) Apply(ctx context.Context,
	read func(context.Context, protocol.DesktopEntryParams) (protocol.DesktopEntry, protocol.RuntimeState, error),
	write func(context.Context, protocol.DesktopMutationParams) (int64, error),
) error {
	row, state, err := read(ctx, c.target)
	if err != nil {
		return err
	}
	if row.Id != c.target.Id || state.ServiceInstanceId != c.target.ServiceInstanceId || state.PrivacyEpoch != c.target.ExpectedEpoch ||
		!slices.Equal(row.Tags, c.original) {
		return errEntryChanged
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	_, err = write(ctx, protocol.DesktopMutationParams{
		Id: c.target.Id, ServiceInstanceId: c.target.ServiceInstanceId, ExpectedEpoch: c.target.ExpectedEpoch,
		Action: "tags", Tags: &c.tags,
	})
	return err
}

func (f *EntryForm) Finish(change *EntryChange, state protocol.RuntimeState, err error) bool {
	if change == nil || f.pending != change {
		return false
	}
	f.pending = nil
	if !f.BoundTo(state) {
		return false
	}
	if errors.Is(err, errEntryChanged) {
		f.feedback = EntryChanged
	} else if err != nil {
		f.feedback = WriteFailed
	}
	return err == nil
}
