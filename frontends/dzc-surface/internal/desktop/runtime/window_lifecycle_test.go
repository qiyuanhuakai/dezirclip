package runtime

import (
	"testing"
	"time"
)

func waitForIdleCallback(t *testing.T, pending <-chan func()) func() {
	t.Helper()
	select {
	case fn := <-pending:
		return fn
	case <-time.After(2 * time.Second):
		t.Fatal("the timer did not dispatch to the UI thread")
		return nil
	}
}

func TestAcceptedWakeInvalidatesQueuedDestructionBeforeHostRead(t *testing.T) {
	var lifecycle WindowLifecycle
	queued := make(chan func(), 3)
	dispatch := func(fn func()) { queued <- fn }
	hidden := func() bool { return true }
	closed := false
	closeWindow := func() { closed = true }

	initial := lifecycle.BeginIdle()
	lifecycle.ScheduleIdle(initial, time.Nanosecond, dispatch, hidden, nil, closeWindow)
	destroy := waitForIdleCallback(t, queued)

	hostRead := make(chan uint64, 1)
	go func() { hostRead <- lifecycle.AcceptWake(dispatch) }()
	accept := waitForIdleCallback(t, queued)
	select {
	case <-hostRead:
		t.Fatal("Host read started before UI accepted wake")
	default:
	}
	accept()
	token := <-hostRead
	destroy()
	if closed || !lifecycle.AcceptsWake(token) {
		t.Fatal("queued destruction invalidated an accepted wake")
	}

	// A late settings reply belongs to the original hide. Only a later
	// explicit hide may schedule destruction for the new idle period.
	lifecycle.ScheduleIdle(initial, time.Nanosecond, dispatch, hidden, nil, closeWindow)
	if lifecycle.idleTimer != nil {
		t.Fatal("an earlier hide's settings reply armed a new timer")
	}
	next := lifecycle.BeginIdle()
	if lifecycle.AcceptsWake(token) {
		t.Fatal("a later hide did not retire an unfinished wake")
	}
	lifecycle.ScheduleIdle(next, time.Nanosecond, dispatch, hidden, nil, closeWindow)
	waitForIdleCallback(t, queued)()
	if !closed {
		t.Fatal("the latest explicit hide did not close the renderer")
	}
}

func TestNewWakeRetiresPendingResumeBeforeTargetCapture(t *testing.T) {
	var lifecycle WindowLifecycle
	old := lifecycle.BeginResume(true, false)
	next := lifecycle.AcceptWake(func(run func()) { run() })
	// A previous Health reply can arrive during the new wake's Host read.
	// It must neither reveal its old frame nor put the newer request to sleep.
	if lifecycle.PendingResume() == old {
		lifecycle.BeginIdle()
	}
	if _, ok := lifecycle.CompleteResume(old); ok || !lifecycle.AcceptsWake(next) {
		t.Fatal("a late reply consumed the next hotkey")
	}
	current := lifecycle.BeginResume(true, false)
	if _, ok := lifecycle.CompleteResume(current); !ok {
		t.Fatal("newest wake did not reach presentation")
	}
}

func TestWindowResumeBelongsToOneRequest(t *testing.T) {
	var lifecycle WindowLifecycle
	old := lifecycle.BeginResume(true, false)
	current := lifecycle.BeginResume(true, true)
	if lifecycle.PendingResume() != current || lifecycle.VisibilityRevision() != current {
		t.Fatal("the latest request is not visible to Host readers")
	}
	if lifecycle.TakeReposition(old) || !lifecycle.TakeReposition(current) || lifecycle.TakeReposition(current) {
		t.Fatal("a superseded Host request changed the window position")
	}
	if _, completed := lifecycle.CompleteResume(old); completed {
		t.Fatal("a superseded request showed the window")
	}
	docked, completed := lifecycle.CompleteResume(current)
	if !completed || !docked ||
		lifecycle.PendingResume() != 0 || lifecycle.VisibilityRevision() != current {
		t.Fatalf("unexpected show state: docked=%v, completed=%v", docked, completed)
	}
	third := lifecycle.BeginResume(false, false)
	lifecycle.CancelResume()
	if _, completed := lifecycle.CompleteResume(third); completed || lifecycle.VisibilityRevision() <= third {
		t.Fatal("a request completed after the window was hidden again")
	}
}
