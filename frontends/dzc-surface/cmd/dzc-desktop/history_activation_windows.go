package main

import (
	"syscall"
	"time"
)

const historyActivationSubclassID = 0x445a50

var (
	historyForeground       = shortcutUser32.NewProc("GetForegroundWindow")
	historyActivationInputs = map[uintptr]*nativeMain{} // Renderer UI thread.
	historyActivationProc   uintptr
)

func init() {
	historyActivationProc = syscall.NewCallback(dispatchHistoryActivation)
}

func (n *nativeMain) installHistoryActivation() {
	window := n.window.NativeHandle()
	if window == 0 || historyActivationInputs[window] == n {
		return
	}
	if ok, _, _ := shortcutSetSubclass.Call(window, historyActivationProc, historyActivationSubclassID, 0); ok != 0 {
		historyActivationInputs[window] = n
	}
}

func (n *nativeMain) takeHistoryActivation() (*string, bool) {
	if n.window != nil && historyActivationInputs[n.window.NativeHandle()] != n {
		return nil, false
	}
	return n.historyActivation.take(time.Now())
}

func historyForegroundWindow() uintptr {
	window, _, _ := historyForeground.Call()
	return window
}

func dispatchHistoryActivation(window uintptr, message uint32, wParam, lParam, id, _ uintptr) uintptr {
	const (
		mouseActivate = 0x21
		leftDown      = 0x201
		activate      = 0x06
		ncDestroy     = 0x82
	)
	if n := historyActivationInputs[window]; n != nil {
		switch message {
		case mouseActivate:
			if lParam>>16&0xffff == leftDown {
				// Read the OS foreground before the default procedure
				// activates this window, without opening a Host connection.
				foreground := historyForegroundWindow()
				if foreground == window {
					foreground = 0
				}
				n.historyActivation = historyActivation{window: foreground, at: time.Now()}
			} else {
				n.historyActivation = historyActivation{}
			}
		case activate:
			if wParam&0xffff == 0 {
				n.historyActivation = historyActivation{}
			}
		case ncDestroy:
			delete(historyActivationInputs, window)
			shortcutRemoveSubclass.Call(window, historyActivationProc, id)
		}
	}
	result, _, _ := shortcutDefSubclass.Call(window, uintptr(message), wParam, lParam)
	return result
}
