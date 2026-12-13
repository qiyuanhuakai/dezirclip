package main

import (
	"context"
	"errors"
	"strconv"
	"time"

	"github.com/egoist/mygo"
)

const (
	minIdleSeconds     = 5
	maxIdleSeconds     = 3600
	defaultIdleSeconds = 60
)

func idleDestroyDelay(enabled, value string) time.Duration {
	if enabled != "true" {
		return 0
	}
	seconds, err := strconv.Atoi(value)
	if err != nil || seconds < minIdleSeconds || seconds > maxIdleSeconds {
		seconds = defaultIdleSeconds
	}
	return time.Duration(seconds) * time.Second
}

func (s *DesktopShell) HideMain(ctx context.Context) error {
	w := mygo.CallerWindow(ctx)
	if w == nil {
		return errors.New("WindowUnavailable")
	}
	mygo.RunOnMain(func() { s.hideMain(w) })
	return nil
}

func (s *DesktopShell) hideMain(w *mygo.Window) {
	s.lifecycle.CancelResume()
	if w.IsDestroyed() {
		return
	}
	s.dock.hidden = false
	s.dock.closeTab()
	s.dock.history.target.Invalidate()
	period := s.lifecycle.BeginIdle()
	var delay time.Duration
	var known bool
	if s.idleCloseDelay != nil {
		// Hiding ends the visible session, including any in-flight settings refresh.
		delay, known = s.idleCloseDelay()
	}
	w.Hide()
	if s.refreshMemory != nil {
		s.refreshMemory()
	}
	s.dock.syncPolling()
	schedule := func(delay time.Duration) {
		s.lifecycle.ScheduleIdle(period, delay, mygo.RunOnMain, func() bool {
			return !w.IsDestroyed() && !w.IsVisible()
		}, s.keepMainAlive, func() {
			s.diagnostics.record("idle-destroy", 0, nil)
			if s.rebuildMain != nil {
				w.Destroy()
			} else {
				w.Close()
			}
		})
	}
	if known {
		schedule(delay)
		return
	}
	go func() {
		settings := (&Library{s.dock.history.actions}).reader().WindowPreferences(context.Background())
		if delay := idleDestroyDelay(settings.IdleDestroy, settings.IdleSeconds); delay > 0 {
			mygo.RunOnMain(func() { schedule(delay) })
		}
	}()
}
