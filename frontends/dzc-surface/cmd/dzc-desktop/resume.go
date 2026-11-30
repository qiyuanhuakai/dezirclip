package main

import (
	"context"
	"time"

	"github.com/egoist/mygo"
	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
)

var prepareShow = mygo.NewEvent[uint64]("main-window-prepare-show")

// The request survives listener installation and is retired only after a fresh
// history page has committed against the same Host and privacy epoch.
func (s *DesktopShell) requestShow(w *mygo.Window, reposition, docked bool) {
	if s.dock.hidden && s.dock.parked.Width > 0 && s.dock.parked.Height > 0 {
		w.SetBounds(s.dock.parked)
		reposition, docked = false, true
	}
	request := s.lifecycle.BeginResume(reposition, docked)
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
	return s.completeResume(ctx, mygo.CallerWindow(ctx), request, instance, epoch)
}

func (s *DesktopShell) completeResume(ctx context.Context, w *mygo.Window, request uint64, instance string, epoch uint64) (bool, error) {
	if w == nil || request == 0 || s.lifecycle.PendingResume() != request {
		return false, nil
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
		if w.IsMinimized() {
			w.Restore()
		}
		restoreMainPosition(w, docked)
		s.dock.hidden = false
		s.dock.shown = time.Now()
		w.Show()
		w.Focus()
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
