package charactersend

import (
	"context"

	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
)

type Scope = protocol.LibraryStateParams

type Outcome uint8

const (
	Failed Outcome = iota
	Copied
	Pasted
)

type Result struct {
	Outcome       Outcome
	TargetMissing bool
	Err           error
}

type Effects struct {
	CanAutoPaste   func(context.Context) (bool, error)
	Send           func(context.Context, protocol.WindowEmojiParams) (string, error)
	ForegroundCopy func(context.Context, error, protocol.WindowEmojiParams) error
}

type Request struct {
	params     protocol.WindowEmojiParams
	manualCopy bool
}

type Controller struct {
	request *Request
}

func (c *Controller) Begin(scope Scope, kind, content string, manualCopy bool) *Request {
	if c.request != nil || scope.ServiceInstanceId == "" {
		return nil
	}
	c.request = &Request{
		params: protocol.WindowEmojiParams{
			ServiceInstanceId: scope.ServiceInstanceId, ExpectedEpoch: scope.ExpectedEpoch,
			Kind: kind, Content: content,
		},
		manualCopy: manualCopy,
	}
	return c.request
}

func (c *Controller) Finish(request *Request, scope Scope) (finished, current bool) {
	if request == nil || c.request != request {
		return false, false
	}
	c.Retire()
	return true, request.params.ServiceInstanceId == scope.ServiceInstanceId && request.params.ExpectedEpoch == scope.ExpectedEpoch
}

func (c *Controller) Retire() { c.request = nil }

func (r *Request) Apply(ctx context.Context, effects Effects) Result {
	params := r.params
	var err error
	if !r.manualCopy {
		params.Paste, err = effects.CanAutoPaste(ctx)
	}
	if canceled := ctx.Err(); canceled != nil {
		return Result{Err: canceled}
	}
	var outcome string
	if err == nil {
		outcome, err = effects.Send(ctx, params)
	}
	if err != nil && !params.Paste && ctx.Err() == nil {
		err = effects.ForegroundCopy(ctx, err, params)
		if err == nil {
			outcome = "completed"
		}
	}
	targetMissing := err == nil && params.Paste && outcome == "target_required"
	if targetMissing && ctx.Err() == nil {
		params.Paste = false
		outcome, err = effects.Send(ctx, params)
	}
	result := Result{TargetMissing: targetMissing, Err: err}
	if err == nil && outcome == "completed" {
		result.Outcome = Copied
		if params.Paste {
			result.Outcome = Pasted
		}
	}
	return result
}
