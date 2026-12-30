package main

import (
	"unsafe"

	"github.com/egoist/mygo"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/internal/desktop/platform"
)

var (
	windowFromPoint = user32.NewProc("WindowFromPoint")
	windowAncestor  = user32.NewProc("GetAncestor")
)

func shouldHideOnMainToggle(w *mygo.Window, passive bool) bool {
	return w.IsVisible() && !w.IsMinimized() &&
		(platform.WindowFocused(w) || passive && passiveMainExposed(w.NativeHandle()))
}

// WS_VISIBLE survives being completely covered. A passive window deliberately
// does not own the foreground, so check whether its content can actually be
// reached. Probe the interior as well as the center to tolerate a small popup.
func passiveMainExposed(hwnd uintptr) bool {
	var bounds struct{ left, top, right, bottom int32 }
	if ok, _, _ := windowRect.Call(hwnd, uintptr(unsafe.Pointer(&bounds))); ok == 0 {
		return false
	}
	width, height := bounds.right-bounds.left, bounds.bottom-bounds.top
	if width <= 0 || height <= 0 {
		return false
	}
	const gaRoot = 2
	for _, p := range [][2]int32{{2, 2}, {1, 1}, {3, 1}, {1, 3}, {3, 3}} {
		x := bounds.left + width*p[0]/4
		y := bounds.top + height*p[1]/4
		// Win64 passes POINT by value, with signed screen coordinates.
		point := uint64(uint32(x)) | uint64(uint32(y))<<32
		hit, _, _ := windowFromPoint.Call(uintptr(point))
		if hit == hwnd {
			return true
		}
		if root, _, _ := windowAncestor.Call(hit, gaRoot); root == hwnd {
			return true
		}
	}
	return false
}

func showPassiveMain(w *mygo.Window) {
	w.ShowInactive()
	// Showing an already visible window can leave it behind the editor.
	// Raise within its existing topmost band, preserving the paste target.
	if !w.IsDestroyed() && !passiveMainExposed(w.NativeHandle()) {
		raisePassiveMain(w.NativeHandle())
	}
}

func raisePassiveMain(hwnd uintptr) {
	const noSize, noMove, noActivate, noOwnerOrder = 0x0001, 0x0002, 0x0010, 0x0200
	moveWindow.Call(hwnd, 0, 0, 0, 0, 0, noSize|noMove|noActivate|noOwnerOrder)
}
