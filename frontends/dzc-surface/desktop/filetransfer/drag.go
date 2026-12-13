package filetransfer

import (
	"context"
	"errors"
	"sync/atomic"

	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
)

// DragView is captured on the UI thread, including the live reveal grant.
type DragView struct {
	State                              protocol.RuntimeState
	Generation                         uint64
	Busy, Failed, Concealed, CanReveal bool
}

type DragRequest struct {
	params     protocol.FileDragParams
	generation uint64
	sent       atomic.Bool
}

func Draggable(row protocol.DesktopEntry) bool {
	switch row.ContentType {
	case "image", "file", "files", "video":
		return row.Id != 0
	}
	return false
}

func PrepareDrag(row protocol.DesktopEntry, generation uint64, view DragView) (*DragRequest, bool) {
	if !Draggable(row) || view.Busy || view.State.ServiceInstanceId == "" {
		return nil, false
	}
	req := &DragRequest{generation: generation, params: protocol.FileDragParams{
		Id: row.Id, ServiceInstanceId: view.State.ServiceInstanceId, ExpectedEpoch: view.State.PrivacyEpoch, Reveal: view.Concealed,
	}}
	if !req.Current(view) {
		return nil, false
	}
	return req, true
}

// Busy belongs to this request once dispatched. Recheck the other facts
// after resolving paths and again before presenting the result.
func (r *DragRequest) Current(view DragView) bool {
	return !view.Failed && view.Generation == r.generation &&
		view.State.ServiceInstanceId == r.params.ServiceInstanceId && view.State.PrivacyEpoch == r.params.ExpectedEpoch &&
		view.Concealed == r.params.Reveal && (!r.params.Reveal || view.CanReveal)
}

func (r *DragRequest) Run(ctx context.Context, send func(context.Context, protocol.FileDragParams) error) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if !r.sent.CompareAndSwap(false, true) {
		return context.Canceled
	}
	return send(ctx, r.params)
}

func (r *DragRequest) NotifyFailure(view DragView, err error) bool {
	return err != nil && !errors.Is(err, context.Canceled) && r.Current(view)
}
