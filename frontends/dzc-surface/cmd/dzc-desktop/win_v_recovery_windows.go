package main

import (
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Windows 11 ARM64 build 26200 can accept RegisterHotKey yet consume
// Win+V before it generates WM_HOTKEY. Do not infer the same behaviour
// for other builds, Windows Server or x64 machines.
func needsWinVRecovery() bool {
	version := windows.RtlGetVersion()
	if version.BuildNumber != 26200 {
		return false
	}
	var process, native uint16
	return windows.IsWow64Process2(windows.CurrentProcess(), &process, &native) == nil &&
		winVRecoveryTarget(version.BuildNumber, version.ProductType, native)
}

func winVRecoveryTarget(build uint32, product byte, native uint16) bool {
	const workstation = 1 // VER_NT_WORKSTATION
	const machineARM64 = 0xaa64
	return build == 26200 && product == workstation && native == machineARM64
}

// The desktop and taskbar can both be visible and responsive before
// Explorer finishes registering its shortcuts. The registration remains
// owned throughout. The resident's bounded startup timer (or a settings
// status request) checks again, without a permanent polling goroutine.
func winVDesktopReady() func() (uintptr, time.Duration) {
	class := windows.StringToUTF16Ptr("Shell_TrayWnd")
	find := user32.NewProc("FindWindowW")
	visible := user32.NewProc("IsWindowVisible")
	var gate winVShellGate
	return func() (uintptr, time.Duration) {
		bar, _, _ := find.Call(uintptr(unsafe.Pointer(class)), 0)
		if bar != 0 {
			if shown, _, _ := visible.Call(bar); shown == 0 {
				bar = 0
			}
		}
		return bar, gate.delay(bar, time.Now(), establishedTaskbar, responsiveTaskbar)
	}
}

type winVShellGate struct {
	bar   uintptr
	after time.Time
	ready bool
}

func (g *winVShellGate) delay(bar uintptr, now time.Time, established, responds func(uintptr) bool) time.Duration {
	const retry = 200 * time.Millisecond
	if bar == 0 {
		*g = winVShellGate{}
		return retry
	}
	if bar != g.bar {
		*g = winVShellGate{bar: bar}
		if !established(bar) {
			g.after = now.Add(1600 * time.Millisecond)
		}
	}
	if now.Before(g.after) {
		return g.after.Sub(now)
	}
	if !g.ready {
		if !responds(bar) {
			return retry
		}
		g.ready = true
	}
	return 0
}

// Do not delay a saved binding on ordinary startup. If the shell's age
// cannot be queried, use the short settling period for a new taskbar.
func establishedTaskbar(bar uintptr) bool {
	var pid uint32
	user32.NewProc("GetWindowThreadProcessId").Call(bar, uintptr(unsafe.Pointer(&pid)))
	process, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return false
	}
	defer windows.CloseHandle(process)
	var created, exit, kernel, user windows.Filetime
	return windows.GetProcessTimes(process, &created, &exit, &kernel, &user) == nil &&
		time.Since(time.Unix(0, created.Nanoseconds())) >= 10*time.Second
}

func responsiveTaskbar(bar uintptr) bool {
	// WM_NULL, SMTO_BLOCK | SMTO_ABORTIFHUNG | SMTO_ERRORONEXIT.
	ok, _, _ := user32.NewProc("SendMessageTimeoutW").Call(bar, 0, 0, 0, 0x23, 80, 0)
	return ok != 0
}

func startWinVRecovery(pressed func()) (func(), error) {
	const whKeyboardLL = 13
	for _, proc := range []*windows.LazyProc{winVKeyState, winVInput, shortcutCallNext} {
		if err := proc.Find(); err != nil {
			return nil, err
		}
	}
	r, err := startShortcutHook(whKeyboardLL, winVCallback, pressed)
	if err != nil {
		return nil, err
	}
	return r.stop, nil
}

var winVKeyState = user32.NewProc("GetAsyncKeyState")
var winVInput = user32.NewProc("SendInput")

func winVDown(key uintptr) bool {
	state, _, _ := winVKeyState.Call(key)
	return state&0x8000 != 0
}

func exactWinV(down func(uintptr) bool) bool {
	return (down(windows.VK_LWIN) || down(windows.VK_RWIN)) &&
		!down(windows.VK_CONTROL) && !down(windows.VK_MENU) && !down(windows.VK_SHIFT)
}

// Check just the virtual key field. No text, scan codes, input history or
// foreground information pass to the resident. The only retained bit is
// whether this worker has already supplied the current Win+V press.
var winVCallback = syscall.NewCallback(func(code int32, message uintptr, data unsafe.Pointer) uintptr {
	next := func() uintptr {
		result, _, _ := shortcutCallNext.Call(0, uintptr(code), message, uintptr(data))
		return result
	}
	if code != 0 || data == nil || *(*uint32)(data) != 'V' {
		return next()
	}
	value, ok := shortcutThreads.Load(windows.GetCurrentThreadId())
	if !ok {
		return next()
	}
	r := value.(*shortcutHook)
	if r.cancelled.Load() {
		return next()
	}
	return r.handleWinV(message, winVDown, next, func() {
		neutralizeBareWin()
		r.deliver()
	})
})

func (r *shortcutHook) handleWinV(message uintptr, down func(uintptr) bool, next func() uintptr, recoverPress func()) uintptr {
	const keyDown, keyUp, sysDown, sysUp = 0x100, 0x101, 0x104, 0x105
	switch message {
	case keyUp, sysUp:
		if r.winVHeld {
			r.winVHeld = false
			return 1
		}
	case keyDown, sysDown:
		if !exactWinV(down) {
			// A release may have happened on a different input desktop.
			// Never let stale repeat state swallow an ordinary paste or V.
			r.winVHeld = false
			return next()
		}
		if r.winVHeld {
			return 1
		}
		// Let the normal MyGo registration deliver the shortcut unless
		// another handler explicitly consumed this exact press.
		result := next()
		if result != 0 && !r.cancelled.Load() {
			r.winVHeld = true
			recoverPress()
		}
		return result
	}
	return next()
}

// A consumed V leaves the shell seeing a bare Windows-key tap, opening
// Start over the paste target. A single non-text VK_NONAME down/up pair
// prevents that. Never replay the chord or inject a real modifier.
func neutralizeBareWin() {
	type keyboard struct {
		key, scan   uint16
		flags, time uint32
		extra       uintptr
	}
	type input struct {
		kind    uint32
		key     keyboard
		padding [2]uint32 // INPUT union also accommodates MOUSEINPUT.
	}
	const keyboardInput, keyUp = 1, 2
	pair := [2]input{
		{kind: keyboardInput, key: keyboard{key: windows.VK_NONAME}},
		{kind: keyboardInput, key: keyboard{key: windows.VK_NONAME, flags: keyUp}},
	}
	winVInput.Call(2, uintptr(unsafe.Pointer(&pair)), unsafe.Sizeof(pair[0]))
}
