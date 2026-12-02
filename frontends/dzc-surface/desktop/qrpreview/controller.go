// Package qrpreview owns the lifetime of a QR preview and its bound copy action.
package qrpreview

import (
	"context"
	"errors"
	"time"

	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
)

type Feedback uint8

const (
	NoFeedback Feedback = iota
	Unavailable
	CopyFailed
	Changed
	Copied
)

var ErrChanged = errors.New("QR source changed after preview")

type Snapshot struct {
	Preview          protocol.DesktopQrPreview
	Loading, Copying bool
	Feedback         Feedback
}

// Controller belongs to one presentation and its serial executor. The worker
// callbacks post results back to that executor before changing any state.
type Controller struct {
	ctx         context.Context
	cancel      context.CancelFunc
	entry       protocol.DesktopEntryParams
	state       Snapshot
	readStarted bool
}

func New(parent context.Context, entry protocol.DesktopEntryParams) *Controller {
	ctx, cancel := context.WithCancel(parent)
	return &Controller{ctx: ctx, cancel: cancel, entry: entry, state: Snapshot{Loading: true}}
}

func (q *Controller) Protected() bool { return q.entry.Reveal }

func (q *Controller) BoundTo(state protocol.RuntimeState) bool {
	return q.ctx.Err() == nil && q.entry.ServiceInstanceId != "" &&
		q.entry.ServiceInstanceId == state.ServiceInstanceId && q.entry.ExpectedEpoch == state.PrivacyEpoch
}

func (q *Controller) State() Snapshot {
	if q.ctx.Err() != nil {
		return Snapshot{}
	}
	return q.state
}

func (q *Controller) CanCopy() bool {
	return q.ctx.Err() == nil && q.state.Preview.ContentSha256 != "" &&
		!q.state.Copying && q.state.Feedback != Changed
}

func (q *Controller) Load(
	read func(context.Context, protocol.DesktopEntryParams) (protocol.DesktopQrPreview, error),
	post func(func() bool),
) {
	if q.ctx.Err() != nil || q.readStarted {
		return
	}
	q.readStarted = true
	request := q.entry
	go func() {
		ctx, cancel := context.WithTimeout(q.ctx, 4*time.Second)
		defer cancel()
		preview, err := read(ctx, request)
		if err == nil {
			err = ctx.Err()
		}
		if q.ctx.Err() != nil {
			return
		}
		post(func() bool {
			if q.ctx.Err() != nil || !q.state.Loading {
				return false
			}
			q.state.Loading = false
			if err != nil || preview.Image == "" || preview.ContentSha256 == "" {
				q.state.Feedback = Unavailable
				return false
			}
			q.state.Preview = preview
			return true
		})
	}()
}

func (q *Controller) Copy(write func(context.Context, protocol.DesktopQrCopyParams) error, post func(func())) bool {
	if !q.CanCopy() {
		return false
	}
	request := protocol.DesktopQrCopyParams{
		Id: q.entry.Id, ServiceInstanceId: q.entry.ServiceInstanceId, ExpectedEpoch: q.entry.ExpectedEpoch,
		Reveal: q.entry.Reveal, ContentSha256: q.state.Preview.ContentSha256,
	}
	q.state.Copying, q.state.Feedback = true, NoFeedback
	go func() {
		ctx, cancel := context.WithTimeout(q.ctx, 5*time.Second)
		defer cancel()
		err := write(ctx, request)
		post(func() {
			if q.ctx.Err() != nil || !q.state.Copying {
				return
			}
			q.state.Copying = false
			switch {
			case err == nil:
				q.state.Feedback = Copied
			case errors.Is(err, ErrChanged):
				q.state.Feedback = Changed
			default:
				q.state.Feedback = CopyFailed
			}
		})
	}()
	return true
}

func (q *Controller) Close() {
	q.cancel()
	q.state = Snapshot{}
}
