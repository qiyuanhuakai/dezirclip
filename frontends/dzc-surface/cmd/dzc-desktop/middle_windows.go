package main

import (
	"errors"
	"log"
	"runtime"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"

	"github.com/egoist/mygo"
	"golang.org/x/sys/windows"
)

type windowMessage struct {
	Window         uintptr
	Message        uint32
	WParam, LParam uintptr
	Time           uint32
	X, Y           int32
	Private        uint32
}

type shortcutHook struct {
	thread    uint32
	cancelled atomic.Bool
	done      chan struct{}
	delivery  chan struct{}
	pressed   func()
	winVHeld  bool // Only accessed by the Win+V worker on its installing thread.
}

var middleActive *shortcutHook // Resident UI thread only.
var shortcutThreads sync.Map
var mouseUser32 = windows.NewLazySystemDLL("user32.dll")
var shortcutCallNext = mouseUser32.NewProc("CallNextHookEx")

const stopShortcutThread = 0x8000 + 0x417

func (r *shortcutHook) deliver() {
	select {
	case r.delivery <- struct{}{}:
		go func() {
			defer func() { <-r.delivery }()
			mygo.RunOnMain(func() {
				if !r.cancelled.Load() {
					r.pressed()
				}
			})
		}()
	default:
	}
}

// Windows delivers a low-level hook on its installing thread. This thread must
// pump messages even while the resident's UI waits for a Host response.
var middleCallback = syscall.NewCallback(func(code int32, message uintptr, data uintptr) uintptr {
	if value, ok := shortcutThreads.Load(windows.GetCurrentThreadId()); ok && code >= 0 {
		registration := value.(*shortcutHook)
		if !registration.cancelled.Load() && (message == 0x207 || message == 0x208) {
			if message == 0x208 {
				registration.deliver()
			}
			return 1
		}
	}
	result, _, _ := shortcutCallNext.Call(0, uintptr(code), message, data)
	return result
})

func registerMiddleShortcut(pressed func()) error {
	if middleActive != nil {
		return errors.New("MiddleShortcutAlreadyRegistered")
	}
	var err error
	middleActive, err = startShortcutHook(14, middleCallback, pressed)
	return err
}

func startShortcutHook(kind, callback uintptr, pressed func()) (*shortcutHook, error) {
	registration := &shortcutHook{done: make(chan struct{}), delivery: make(chan struct{}, 1), pressed: pressed}
	ready := make(chan error, 1)
	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		defer close(registration.done)
		defer registration.cancelled.Store(true)
		registration.thread = windows.GetCurrentThreadId()
		var message windowMessage
		mouseUser32.NewProc("PeekMessageW").Call(uintptr(unsafe.Pointer(&message)), 0, 0, 0, 0)
		module, _, err := windows.NewLazySystemDLL("kernel32.dll").NewProc("GetModuleHandleW").Call(0)
		if module == 0 {
			ready <- err
			return
		}
		shortcutThreads.Store(registration.thread, registration)
		defer shortcutThreads.Delete(registration.thread)
		hook, _, err := mouseUser32.NewProc("SetWindowsHookExW").Call(kind, callback, module, 0)
		if hook == 0 {
			ready <- err
			return
		}
		defer mouseUser32.NewProc("UnhookWindowsHookEx").Call(hook)
		ready <- nil
		getMessage := mouseUser32.NewProc("GetMessageW")
		for {
			result, _, err := getMessage.Call(uintptr(unsafe.Pointer(&message)), 0, 0, 0)
			if int32(result) == -1 {
				log.Printf("Desktop shortcut message loop failed: %v", err)
				return
			}
			if result == 0 || message.Message == stopShortcutThread || registration.cancelled.Load() {
				return
			}
		}
	}()
	if err := <-ready; err != nil {
		<-registration.done
		return nil, err
	}
	return registration, nil
}

func unregisterMiddleShortcut() {
	if middleActive == nil {
		return
	}
	middleActive.stop()
	middleActive = nil
}

func (registration *shortcutHook) stop() {
	registration.cancelled.Store(true)
	result, _, err := mouseUser32.NewProc("PostThreadMessageW").Call(uintptr(registration.thread), stopShortcutThread, 0, 0)
	if result == 0 {
		log.Printf("Desktop shortcut cancellation failed: %v", err)
	}
	select {
	case <-registration.done:
	case <-time.After(2 * time.Second):
		log.Print("Desktop shortcut shutdown timed out; delivery disabled")
	}
}
