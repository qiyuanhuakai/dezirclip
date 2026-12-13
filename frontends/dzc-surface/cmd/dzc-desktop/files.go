package main

import (
	"context"
	"errors"
	"sync/atomic"

	"github.com/egoist/mygo"
	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/filetransfer"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/internal/desktop/application"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/internal/desktop/platform"
)

var fileDragPending atomic.Bool

func (l *Library) DropFiles(ctx context.Context, params protocol.FileDropParams) error {
	if mygo.CallerWindow(ctx) == nil {
		return errors.New("WindowUnavailable")
	}
	_, err := l.dropFiles(ctx, params)
	return err
}

func (l *Library) dropFiles(ctx context.Context, params protocol.FileDropParams) (bool, error) {
	return filetransfer.DispatchDrop(ctx, params, platform.NativeWayland(), fileDragPending.Load(),
		func(ctx context.Context, params protocol.FileDropParams) error {
			return application.DropFiles(ctx, l.owner, params)
		},
		func(ctx context.Context, params protocol.FileDropParams) error {
			return application.ImportDroppedFiles(ctx, l.owner, params)
		},
	)
}

func (l *Library) DragFiles(ctx context.Context, params protocol.FileDragParams) error {
	return l.dragFiles(ctx, mygo.CallerWindow(ctx), params, nil)
}

func (l *Library) dragFiles(ctx context.Context, window *mygo.Window, params protocol.FileDragParams, current func() bool) error {
	if window == nil {
		return errors.New("WindowUnavailable")
	}
	if !fileDragPending.CompareAndSwap(false, true) {
		return errors.New("FileDragBusy")
	}
	if !window.IsVisible() {
		fileDragPending.Store(false)
		return errors.New("WindowUnavailable")
	}
	paths, err := application.DragFilePaths(ctx, l.owner, params)
	if err != nil {
		fileDragPending.Store(false)
		return err
	}
	done := make(chan error, 1)
	// Keep self-drops blocked until the system finishes the gesture, even
	// when the initiating renderer context is cancelled meanwhile.
	window.Update(func() {
		finish := func(err error) {
			fileDragPending.Store(false)
			done <- err
		}
		if err := ctx.Err(); err != nil {
			finish(err)
			return
		}
		if window.IsDestroyed() || !window.IsVisible() {
			finish(errors.New("WindowUnavailable"))
			return
		}
		if current != nil && !current() {
			finish(context.Canceled)
			return
		}
		startFileDrag(window, paths, finish)
	})
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
		return ctx.Err()
	}
}
