package runtime

import (
	"sync/atomic"
	"time"
)

// WindowLifecycle owns the idle timer and the window's pending reveal.
// Transitions run on the UI thread. Background work can read PendingResume
// and VisibilityRevision, then recheck the request on the UI thread.
type WindowLifecycle struct {
	resume         atomic.Uint64 // Low bit indicates a pending reveal.
	docked         bool
	reposition     bool
	idleGeneration uint64
	idleTimer      *time.Timer
}

type IdlePeriod struct {
	generation uint64
	hiddenAt   time.Time
}

func (w *WindowLifecycle) BeginResume(reposition, docked bool) uint64 {
	w.CancelIdle()
	w.docked = docked
	w.reposition = reposition
	request := w.VisibilityRevision() + 1
	w.resume.Store(request<<1 | 1)
	return request
}

func (w *WindowLifecycle) CancelResume() {
	w.resume.Store((w.VisibilityRevision() + 1) << 1)
}

func (w *WindowLifecycle) VisibilityRevision() uint64 { return w.resume.Load() >> 1 }

func (w *WindowLifecycle) PendingResume() uint64 {
	state := w.resume.Load()
	if state&1 == 0 {
		return 0
	}
	return state >> 1
}

func (w *WindowLifecycle) TakeReposition(request uint64) bool {
	if request == 0 || w.PendingResume() != request || !w.reposition {
		return false
	}
	w.reposition = false
	return true
}

func (w *WindowLifecycle) CompleteResume(request uint64) (docked, accepted bool) {
	if request == 0 || w.PendingResume() != request {
		return false, false
	}
	w.resume.Store(request << 1)
	return w.docked, true
}

// AcceptWake supersedes both a queued destruction and a previous reveal
// before a foreground Host request can block. Otherwise an old Health
// reply could show the previous frame or cancel this wake while it waits.
func (w *WindowLifecycle) AcceptWake(dispatch func(func())) uint64 {
	accepted := make(chan uint64, 1)
	dispatch(func() {
		w.CancelIdle()
		if w.PendingResume() != 0 {
			w.CancelResume()
		}
		accepted <- w.idleGeneration
	})
	return <-accepted
}

func (w *WindowLifecycle) AcceptsWake(token uint64) bool { return w.idleGeneration == token }

func (w *WindowLifecycle) CancelIdle() {
	w.idleGeneration++
	if w.idleTimer != nil {
		w.idleTimer.Stop()
		w.idleTimer = nil
	}
}

// BeginIdle is called only for an explicit hide. A temporary hide for docking
// or a native dialog still leaves the renderer available.
func (w *WindowLifecycle) BeginIdle() IdlePeriod {
	w.CancelIdle()
	return IdlePeriod{w.idleGeneration, time.Now()}
}

func (w *WindowLifecycle) ScheduleIdle(period IdlePeriod, delay time.Duration, dispatch func(func()), hidden, keepAlive func() bool, closeWindow func()) {
	if delay <= 0 || !w.AcceptsWake(period.generation) || !hidden() || w.idleTimer != nil {
		return
	}
	var schedule func(time.Duration)
	schedule = func(wait time.Duration) {
		w.idleTimer = time.AfterFunc(wait, func() {
			dispatch(func() {
				if !w.AcceptsWake(period.generation) {
					return
				}
				w.idleTimer = nil
				if !hidden() {
					return
				}
				if keepAlive != nil && keepAlive() {
					schedule(time.Second)
					return
				}
				closeWindow()
			})
		})
	}
	schedule(time.Until(period.hiddenAt.Add(delay)))
}
