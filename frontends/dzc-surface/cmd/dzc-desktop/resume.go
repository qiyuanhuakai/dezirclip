package main

import (
	"context"
	"time"

	"github.com/egoist/mygo"
	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/internal/desktop/platform"
)

var prepareShow = mygo.NewEvent[uint64]("main-window-prepare-show")

// The request survives listener installation and is retired only after a fresh
// history page has committed against the same Host and privacy epoch.
func (s *DesktopShell) requestShow(w *mygo.Window, reposition, docked, keyboard bool) {
	if s.dock.hidden {
		reposition, docked = false, true
	}
	if docked {
		if s.lifecycle.PendingResume() != 0 {
			return
		}
		s.dock.history.target.Capture(context.Background())
	}
	request := s.lifecycle.BeginResume(reposition, docked)
	s.focusOnResume = keyboard
	if s.refreshMemory != nil {
		s.refreshMemory()
	}
	s.resumeStarted = time.Now()
	if s.nativePrepare != nil {
		s.nativePrepare(request)
		return
	}
	prepareShow.Emit(w, request)
}

func (s *DesktopShell) ResumeRequest() *uint64 {
	request := s.lifecycle.PendingResume()
	if request == 0 {
		return nil
	}
	return &request
}

func (s *DesktopShell) CompleteResume(ctx context.Context, request uint64, instance string, epoch uint64) (bool, error) {
	return s.completeResume(ctx, mygo.CallerWindow(ctx), request, instance, epoch, false)
}

func (s *DesktopShell) completeResume(ctx context.Context, w *mygo.Window, request uint64, instance string, epoch uint64, followPointer bool) (bool, error) {
	if w == nil || request == 0 || s.lifecycle.PendingResume() != request {
		return false, nil
	}
	if followPointer && platform.NativeWayland() && !s.positionWaylandResume(ctx, w, request) {
		return false, ctx.Err()
	}
	var state protocol.RuntimeState
	if err := s.dock.history.actions.DesktopCall(ctx, protocol.MethodHealth, struct{}{}, "RuntimeState", &state); err != nil {
		return false, err
	}
	if state.ServiceInstanceId != instance || state.PrivacyEpoch != epoch {
		return false, nil
	}
	done := make(chan bool, 1)
	mygo.RunOnMain(func() {
		if ctx.Err() != nil || w.IsDestroyed() {
			done <- false
			return
		}
		docked, accepted := s.lifecycle.CompleteResume(request)
		if !accepted {
			done <- false
			return
		}
		active := !s.passiveReveal || s.focusOnResume
		if active && w.IsMinimized() {
			w.Restore()
		}
		s.dock.hidden = false
		s.dock.shown = time.Now()
		if parked := s.dock.parked; docked && parked.Width > 0 && parked.Height > 0 {
			showDockedMain(w, parked, active)
		} else {
			restoreMainPosition(w, docked)
			if active {
				w.Show()
			} else {
				showPassiveMain(w)
			}
		}
		if active {
			w.Focus()
		}
		stage := "React preparation and show"
		if s.nativePrepare != nil {
			stage = "Native preparation and show"
		}
		desktopTiming(stage, s.resumeStarted)
		done <- true
	})
	select {
	case accepted := <-done:
		return accepted, nil
	case <-ctx.Done():
		return false, ctx.Err()
	}
}

func (s *DesktopShell) positionWaylandResume(ctx context.Context, w *mygo.Window, request uint64) bool {
	done := make(chan bool, 1)
	mygo.RunOnMain(func() {
		current := func() bool {
			return ctx.Err() == nil && !w.IsDestroyed() && s.lifecycle.PendingResume() == request
		}
		if !current() || s.pointerPositioning == request {
			done <- false
			return
		}
		if w.IsVisible() || !platform.IsLayerShell(w) || !s.lifecycle.TakeReposition(request) {
			done <- true
			return
		}
		started := platform.ProbeLayerPointer(func(cursor mygo.Point, output mygo.Rectangle, found bool) {
			if s.pointerPositioning == request {
				s.pointerPositioning = 0
			}
			if !current() {
				done <- false
				return
			}
			if found && output.Width > 0 && output.Height > 0 && !w.IsVisible() {
				width, height := w.Size()
				point := platform.NearCursor(cursor, output, width, height)
				w.SetPosition(point.X, point.Y)
			}
			done <- true
		})
		if started {
			s.pointerPositioning = request
		} else {
			done <- true
		}
	})
	select {
	case positioned := <-done:
		return positioned
	case <-ctx.Done():
		return false
	}
}
