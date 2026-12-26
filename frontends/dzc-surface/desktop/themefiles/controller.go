package themefiles

import (
	"context"

	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
)

type Scope = protocol.LibraryStateParams

type Action uint8

const (
	Import Action = iota
	Export
	Remove
)

type Target struct {
	ID, Name, Format string
}

type Notice uint8

const (
	NoNotice Notice = iota
	DialogFailed
	ImportFailed
	ApplyFailed
	ExportFailed
	RemoveFailed
	Imported
	Exported
	Removed
)

type Result struct {
	Notice  Notice
	Refresh bool
}

type Request struct {
	scope  Scope
	action Action
	target Target
}

func (r *Request) Action() Action { return r.action }
func (r *Request) Target() Target { return r.target }

type Effects struct {
	Import func(context.Context, string, Scope) (string, error)
	Choose func(context.Context, string, Scope) error
	Export func(context.Context, string, string, Scope) error
	Remove func(context.Context, string, Scope) error
}

// Controller owns one chooser and its authorized write on the UI thread.
type Controller struct {
	pending *Request
	writing bool
}

func (c *Controller) Busy() bool { return c.pending != nil }

func (c *Controller) Begin(action Action, target Target, scope Scope) *Request {
	if c.Busy() || scope.ServiceInstanceId == "" || (action != Import && target.ID == "") {
		return nil
	}
	c.pending = &Request{scope: scope, action: action, target: target}
	return c.pending
}

func (c *Controller) Current(request *Request, scope Scope) bool {
	return request != nil && c.pending == request && request.scope == scope
}

func (c *Controller) BeginWrite(request *Request, current Scope, confirmed bool) bool {
	if !confirmed || c.writing || !c.Current(request, current) {
		return false
	}
	c.writing = true
	return true
}

func (c *Controller) Finish(request *Request, current Scope) bool {
	if request == nil || c.pending != request {
		return false
	}
	c.Retire()
	return request.scope == current
}

func (c *Controller) Retire() { c.pending, c.writing = nil, false }

func (r *Request) Apply(ctx context.Context, path string, effects Effects) Result {
	switch r.action {
	case Import:
		id, err := effects.Import(ctx, path, r.scope)
		if err != nil {
			return Result{Notice: ImportFailed, Refresh: true}
		}
		if effects.Choose == nil {
			return Result{Notice: Imported, Refresh: true}
		}
		if ctx.Err() != nil {
			return Result{Notice: ApplyFailed, Refresh: true}
		}
		if err := effects.Choose(ctx, "custom:"+id, r.scope); err != nil {
			return Result{Notice: ApplyFailed, Refresh: true}
		}
		return Result{Notice: Imported, Refresh: true}
	case Export:
		if err := effects.Export(ctx, r.target.ID, path, r.scope); err != nil {
			return Result{Notice: ExportFailed}
		}
		return Result{Notice: Exported}
	case Remove:
		if err := effects.Remove(ctx, r.target.ID, r.scope); err != nil {
			return Result{Notice: RemoveFailed, Refresh: true}
		}
		return Result{Notice: Removed, Refresh: true}
	default:
		return Result{}
	}
}
