package platform

import (
	"sync"
	"time"

	"github.com/ebitengine/purego"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// GDK reports modifier and mouse-button state against the same root coordinates as GTK.
var gdkPointer = sync.OnceValue(func() func() (mygo.Point, uint32, bool) {
	lib, err := purego.Dlopen("libgdk-3.so.0", purego.RTLD_NOW|purego.RTLD_LOCAL)
	if err != nil {
		return nil
	}
	var rootWindow func() uintptr
	var pointer func(uintptr, *int32, *int32, *uint32) uintptr
	purego.RegisterLibFunc(&rootWindow, lib, "gdk_get_default_root_window")
	purego.RegisterLibFunc(&pointer, lib, "gdk_window_get_pointer")
	return func() (mygo.Point, uint32, bool) {
		window := rootWindow()
		if window == 0 {
			return mygo.Point{}, 0, false
		}
		var x, y int32
		var mask uint32
		pointer(window, &x, &y, &mask)
		return mygo.Point{X: int(x), Y: int(y)}, mask, true
	}
})

func RootPointer() (mygo.Point, uint32, bool) {
	if read := gdkPointer(); read != nil {
		return read()
	}
	return mygo.Point{}, 0, false
}

var moveX11Window = sync.OnceValue(func() func(uintptr, int32, int32) {
	lib, err := purego.Dlopen("libgtk-3.so.0", purego.RTLD_NOW|purego.RTLD_LOCAL)
	if err != nil {
		return nil
	}
	var position func(uintptr, int32)
	var move func(uintptr, int32, int32)
	purego.RegisterLibFunc(&position, lib, "gtk_window_set_position")
	purego.RegisterLibFunc(&move, lib, "gtk_window_move")
	return func(handle uintptr, x, y int32) {
		position(handle, 0) // GTK_WIN_POS_NONE
		move(handle, x, y)
	}
})

// MoveX11Window replaces the initial centering hint without queuing a resize.
func MoveX11Window(window *mygo.Window, point mygo.Point) {
	if move := moveX11Window(); move != nil && window.NativeHandle() != 0 {
		move(window.NativeHandle(), int32(point.X), int32(point.Y))
		return
	}
	window.SetPosition(point.X, point.Y)
}

func PrimaryPointerDown() bool {
	_, mask, _ := RootPointer()
	return mask&(1<<8) != 0
}

var pointerOnWaylandSurface = sync.OnceValue(func() func(uintptr, *uint32) (mygo.Point, bool) {
	gdk, err := purego.Dlopen("libgdk-3.so.0", purego.RTLD_NOW|purego.RTLD_LOCAL)
	if err != nil {
		return nil
	}
	gtk, err := purego.Dlopen("libgtk-3.so.0", purego.RTLD_NOW|purego.RTLD_LOCAL)
	if err != nil {
		return nil
	}
	var displayDefault func() uintptr
	var seatDefault, seatPointer, widgetWindow, topLevel func(uintptr) uintptr
	var windowAtPointer func(uintptr, *int32, *int32) uintptr
	var devicePosition func(uintptr, uintptr, *int32, *int32, *uint32) uintptr
	purego.RegisterLibFunc(&displayDefault, gdk, "gdk_display_get_default")
	purego.RegisterLibFunc(&seatDefault, gdk, "gdk_display_get_default_seat")
	purego.RegisterLibFunc(&seatPointer, gdk, "gdk_seat_get_pointer")
	purego.RegisterLibFunc(&windowAtPointer, gdk, "gdk_device_get_window_at_position")
	purego.RegisterLibFunc(&devicePosition, gdk, "gdk_window_get_device_position")
	purego.RegisterLibFunc(&topLevel, gdk, "gdk_window_get_toplevel")
	purego.RegisterLibFunc(&widgetWindow, gtk, "gtk_widget_get_window")
	return func(handle uintptr, buttons *uint32) (mygo.Point, bool) {
		display := displayDefault()
		if handle == 0 || display == 0 {
			return mygo.Point{}, false
		}
		seat := seatDefault(display)
		if seat == 0 {
			return mygo.Point{}, false
		}
		pointer := seatPointer(seat)
		window := widgetWindow(handle)
		if pointer == 0 || window == 0 {
			return mygo.Point{}, false
		}
		var x, y int32
		surface := windowAtPointer(pointer, &x, &y)
		if buttons != nil {
			devicePosition(window, pointer, nil, nil, buttons)
		}
		return mygo.Point{X: int(x), Y: int(y)}, surface != 0 && topLevel(surface) == window
	}
})

// WaylandPointerState reports whether the pointer is over this surface and
// whether a mouse button is held according to its GDK seat.
func WaylandPointerState(window *mygo.Window) (inside, pressed bool) {
	if contains := pointerOnWaylandSurface(); contains != nil {
		var mask uint32
		_, inside = contains(window.NativeHandle(), &mask)
		pressed = mask&(7<<8) != 0
	}
	return inside, pressed
}

func PointerOnWaylandSurface(window *mygo.Window) bool {
	if contains := pointerOnWaylandSurface(); contains != nil {
		_, inside := contains(window.NativeHandle(), nil)
		return inside
	}
	return false
}

type layerShellAPI struct {
	isWindow     func(uintptr) int32
	supported    func() int32
	anchor       func(uintptr, int32, int32)
	layer        func(uintptr, int32)
	zone         func(uintptr, int32)
	keyboardMode func(uintptr, int32)
	monitor      func(uintptr, uintptr)
	show         func(uintptr)
}

const (
	layerKeyboardNone      = 0
	layerKeyboardExclusive = 1
)

var layerShell = sync.OnceValue(func() layerShellAPI {
	var api layerShellAPI
	lib, err := purego.Dlopen("libgtk-layer-shell.so.0", purego.RTLD_NOW|purego.RTLD_LOCAL)
	if err != nil {
		return api
	}
	for _, method := range []struct {
		name string
		fn   any
	}{
		{"gtk_layer_is_layer_window", &api.isWindow},
		{"gtk_layer_is_supported", &api.supported},
		{"gtk_layer_set_anchor", &api.anchor},
		{"gtk_layer_set_layer", &api.layer},
		{"gtk_layer_set_exclusive_zone", &api.zone},
		{"gtk_layer_set_keyboard_mode", &api.keyboardMode},
		{"gtk_layer_set_monitor", &api.monitor},
		{"gtk_widget_show", &api.show},
	} {
		if symbol, err := purego.Dlsym(lib, method.name); err == nil {
			purego.RegisterFunc(method.fn, symbol)
		}
	}
	return api
})

func SupportsLayerOutput() bool {
	if !NativeWayland() {
		return false
	}
	api := layerShell()
	return api.isWindow != nil && api.anchor != nil && api.keyboardMode != nil &&
		api.show != nil && api.supported != nil && api.supported() != 0
}

func SupportsLayerPointerProbe() bool {
	api := layerShell()
	return SupportsLayerOutput() && api.layer != nil && api.zone != nil && pointerOnWaylandSurface() != nil
}

// CenterQuickPaste makes a hidden layer panel open on the compositor's
// active output. Setting its size may previously have pinned a monitor.
func CenterQuickPaste(window *mygo.Window) {
	window.Center()
	if monitor := layerShell().monitor; monitor != nil && IsLayerShell(window) {
		monitor(window.NativeHandle(), 0)
	}
}

// ProbeLayerPointer reads the pointer only while it belongs to an overlay
// selected by the compositor. The overlay never requests keyboard focus.
func ProbeLayerPointer(complete func(mygo.Point, mygo.Rectangle, bool)) bool {
	if !SupportsLayerPointerProbe() {
		return false
	}
	api, pointer := layerShell(), pointerOnWaylandSurface()
	probe := mygo.NewWindow(mygo.WindowOptions{
		Hidden: true, Panel: true, Frameless: true, Transparent: true, DisableShadow: true,
		Content: ui.View(func(*ui.Context) {}),
	})
	if !IsLayerShell(probe) {
		probe.Close()
		return false
	}
	handle := probe.NativeHandle()
	api.layer(handle, 3) // Overlay is above other panels on this output.
	api.zone(handle, -1)
	api.keyboardMode(handle, layerKeyboardNone)
	for edge := range int32(4) {
		api.anchor(handle, edge, 1)
	}
	_ = probe.SetBackgroundColor("#00000000")
	api.show(handle)

	deadline := time.Now().Add(120 * time.Millisecond)
	var inspect func()
	inspect = func() {
		local, over := pointer(handle, nil)
		if !over && time.Now().Before(deadline) {
			time.AfterFunc(16*time.Millisecond, func() { mygo.RunOnMain(inspect) })
			return
		}
		output := mygo.Screen.DisplayMatching(probe.Bounds()).Bounds
		probe.Close()
		complete(mygo.Point{X: output.X + local.X, Y: output.Y + local.Y}, output, over)
	}
	time.AfterFunc(16*time.Millisecond, func() { mygo.RunOnMain(inspect) })
	return true
}

// ShowLayerOutput maps a fullscreen overlay on the compositor's selected output.
func ShowLayerOutput(window *mygo.Window, interactive bool) bool {
	api := layerShell()
	if api.anchor == nil || api.keyboardMode == nil || api.show == nil || !IsLayerShell(window) {
		return false
	}
	handle := window.NativeHandle()
	if interactive {
		if api.layer == nil || api.zone == nil {
			return false
		}
		api.layer(handle, 3)
		api.zone(handle, -1)
		api.keyboardMode(handle, layerKeyboardExclusive)
	} else {
		api.keyboardMode(handle, layerKeyboardNone)
		window.SetIgnoreMouseEvents(true)
	}
	for edge := range int32(4) {
		api.anchor(handle, edge, 1)
	}
	// Map the configured GTK window directly so MyGo does not change the keyboard mode.
	api.show(handle)
	return true
}

// RemapLayerTab pins the small tab to its output and releases the keyboard.
// Call on the UI thread outside of a drawing callback.
func RemapLayerTab(window *mygo.Window, bounds mygo.Rectangle) {
	api := layerShell()
	if !IsLayerShell(window) {
		return
	}
	if api.keyboardMode == nil || api.show == nil {
		window.SetContentBounds(bounds)
		return
	}
	// KWin can keep keyboard focus while the existing surface remains mapped.
	window.Hide()
	window.SetContentBounds(bounds)
	handle := window.NativeHandle()
	api.keyboardMode(handle, layerKeyboardNone)
	api.show(handle)
}

func RestoreLayerKeyboardFocus(window *mygo.Window) {
	if set := layerShell().keyboardMode; set != nil && IsLayerShell(window) {
		set(window.NativeHandle(), layerKeyboardExclusive)
	}
}

// SetHistoryBehindSelector changes stacking without remapping the main window.
func SetHistoryBehindSelector(window *mygo.Window, behind bool) {
	state := historyLayerWindows[window]
	state.selector = behind
	updateHistoryLayer(window, state)
}

// SetHistoryBehindDialog yields to an ordinary Wayland toplevel. Call on the UI thread.
func SetHistoryBehindDialog(window *mygo.Window, behind bool) {
	state := historyLayerWindows[window]
	if behind {
		state.dialogs++
	} else if state.dialogs > 0 {
		state.dialogs--
	}
	updateHistoryLayer(window, state)
}

type historyLayerState struct {
	selector bool
	dialogs  int
}

var historyLayerWindows = make(map[*mygo.Window]historyLayerState)

func updateHistoryLayer(window *mygo.Window, state historyLayerState) {
	if window == nil || window.IsDestroyed() {
		delete(historyLayerWindows, window)
		return
	}
	set := layerShell().layer
	if set == nil || !IsLayerShell(window) {
		return
	}
	if state == historyLayerWindows[window] {
		return
	}
	if state == (historyLayerState{}) {
		delete(historyLayerWindows, window)
	} else {
		historyLayerWindows[window] = state
	}
	const bottom, top, overlay int32 = 1, 2, 3
	layer := overlay
	if state.dialogs > 0 {
		layer = bottom
	} else if state.selector {
		layer = top
	}
	set(window.NativeHandle(), layer)
	window.Invalidate()
}

func IsLayerShell(window *mygo.Window) bool {
	if !NativeWayland() || window == nil {
		return false
	}
	check := layerShell().isWindow
	handle := window.NativeHandle()
	return check != nil && handle != 0 && check(handle) != 0
}
