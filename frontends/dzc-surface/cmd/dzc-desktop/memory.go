package main

import (
	"time"

	"github.com/egoist/mygo"
)

// MyGo releases its surface caches after two seconds without frames.
const hiddenWorkingSetTrimDelay = 3 * time.Second

// Changes and callbacks are serialized by the window thread. Stopping the
// timer alone cannot withdraw an already posted callback from a previous hide.
type hiddenTrim struct {
	timer      *time.Timer
	generation uint64
}

func (h *hiddenTrim) change(hidden bool, post func(func()), trim func()) {
	h.generation++
	if h.timer != nil {
		h.timer.Stop()
		h.timer = nil
	}
	if !hidden {
		return
	}
	period := h.generation
	h.timer = time.AfterFunc(hiddenWorkingSetTrimDelay, func() {
		post(func() {
			if h.generation == period {
				h.timer = nil
				trim()
			}
		})
	})
}

// Visibility includes pinned previews, native panels and the main window in
// the separate desktop process.
func installMemoryPolicy(extraVisible func() bool) func() {
	// A renderer launched by an idle resident can inherit its low priority.
	setProcessMemoryBackground(false)
	background := false
	var pending hiddenTrim
	refresh := func() {
		visible := extraVisible()
		for _, window := range mygo.Windows() {
			visible = visible || (!window.IsDestroyed() && window.IsVisible())
		}
		if next := !visible; next != background {
			background = next
			setProcessMemoryBackground(next)
			pending.change(next, func(fn func()) { mygo.RunOnMain(fn) }, trimHiddenWorkingSet)
		}
	}
	mygo.App.OnWindowCreated(func(window *mygo.Window) {
		window.OnShow(refresh)
		window.OnHide(refresh)
		window.OnClosed(refresh)
	})
	return refresh
}
