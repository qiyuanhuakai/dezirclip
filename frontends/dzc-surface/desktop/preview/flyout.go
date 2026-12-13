package preview

import (
	"context"

	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
)

// Flyout owns the current hover presentation on its serial UI executor.
// Workers get an immutable ticket and post results back to that executor.
type Flyout struct {
	sequence uint64
	current  *Presentation
}

type Presentation struct {
	params protocol.DesktopEntryParams
	ctx    context.Context
	cancel context.CancelFunc
}

func (p *Presentation) Params() protocol.DesktopEntryParams { return p.params }
func (p *Presentation) Context() context.Context            { return p.ctx }

func (f *Flyout) Sequence() uint64 { return f.sequence }

// Entry returns a copy of the identity and permissions used to load this
// flyout. A pin must use the same ticket even if the history has reloaded.
func (f *Flyout) Entry() (protocol.DesktopEntryParams, bool) {
	if f.current == nil {
		return protocol.DesktopEntryParams{}, false
	}
	return f.current.Params(), true
}

func (f *Flyout) EntryID() int64 {
	if f.current == nil {
		return 0
	}
	return f.current.params.Id
}

// Replace advances the sequence even when the request hides the flyout.
// Older events cannot resurrect a dismissed presentation.
func (f *Flyout) Replace(sequence uint64, params protocol.DesktopEntryParams, visible bool) (*Presentation, bool) {
	if sequence <= f.sequence {
		return nil, false
	}
	f.sequence = sequence
	f.Clear()
	if params.Id == 0 || !visible {
		return nil, true
	}
	ctx, cancel := context.WithCancel(context.Background())
	f.current = &Presentation{params: params, ctx: ctx, cancel: cancel}
	return f.current, true
}

func (f *Flyout) Current(p *Presentation) bool {
	return p != nil && f.current == p && p.ctx.Err() == nil
}

func (f *Flyout) Clear() {
	if f.current != nil {
		f.current.cancel()
		f.current = nil
	}
}
