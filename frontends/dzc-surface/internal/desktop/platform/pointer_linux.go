package platform

import (
	"sync"
	"time"

	"github.com/ebitengine/purego"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

type x11PointerAPI struct {
	query func(uintptr, uint64, *uint64, *uint64, *int32, *int32, *int32, *int32, *uint32) int32
	move  func(uintptr, uint64, int32, int32) int32
	flush func(uintptr) int32
}

var x11Pointer = sync.OnceValue(func() *x11PointerAPI {
	var api x11PointerAPI
	if !bindNativeSymbols(x11Library(),
		nativeBinding{"XQueryPointer", &api.query},
		nativeBinding{"XMoveWindow", &api.move},
		nativeBinding{"XFlush", &api.flush},
	) {
		return nil
	}
	return &api
})

// RootPointer reads the X11 root position and buttons from GDK's own X connection.
func RootPointer() (mygo.Point, uint32, bool) {
	if NativeWayland() {
		return mygo.Point{}, 0, false
	}
	gtk, x11, pointer := gtk4Window(), x11Gdk(), x11Pointer()
	if gtk == nil || x11 == nil || pointer == nil {
		return mygo.Point{}, 0, false
	}
	display := gtk.defaultDisplay()
	connection, root := x11.connection(display)
	if connection == 0 || root == 0 {
		return mygo.Point{}, 0, false
	}
	var rootWindow, child uint64
	var x, y, localX, localY int32
	var mask uint32
	if pointer.query(connection, root, &rootWindow, &child, &x, &y, &localX, &localY, &mask) == 0 {
		return mygo.Point{}, 0, false
	}
	scale := int32(1)
	if monitor := x11.primaryMonitor(display); monitor != 0 {
		scale = max(x11.monitorScale(monitor), 1)
	}
	return mygo.Point{X: int(x / scale), Y: int(y / scale)}, mask, true
}

// MoveX11Window moves the realized GTK4 surface without changing its size.
func MoveX11Window(window *mygo.Window, point mygo.Point) {
	gtk, x11, pointer := gtk4Window(), x11Gdk(), x11Pointer()
	if handle := window.NativeHandle(); handle != 0 && gtk != nil && x11 != nil && pointer != nil {
		if surface := gtk.nativeSurface(handle); surface != 0 {
			connection, _ := x11.connection(gtk.surfaceDisplay(surface))
			if connection != 0 {
				if id := x11.xid(surface); id != 0 {
					scale := max(gtk.surfaceScale(surface), 1)
					pointer.move(connection, id, int32(point.X)*scale, int32(point.Y)*scale)
					pointer.flush(connection)
					return
				}
			}
		}
	}
	window.SetPosition(point.X, point.Y)
}

func PrimaryPointerDown() bool {
	_, mask, _ := RootPointer()
	return mask&(1<<8) != 0
}

func pointerOnWaylandSurface(handle uintptr, buttons *uint32) (mygo.Point, bool) {
	gtk := gtk4Window()
	if gtk == nil || handle == 0 {
		return mygo.Point{}, false
	}
	surface := gtk.nativeSurface(handle)
	if surface == 0 {
		return mygo.Point{}, false
	}
	display := gtk.surfaceDisplay(surface)
	if display == 0 {
		return mygo.Point{}, false
	}
	seat := gtk.defaultSeat(display)
	if seat == 0 {
		return mygo.Point{}, false
	}
	pointer := gtk.seatPointer(seat)
	if pointer == 0 {
		return mygo.Point{}, false
	}
	var x, y float64
	inside := gtk.devicePosition(surface, pointer, &x, &y, buttons)
	return mygo.Point{X: int(x), Y: int(y)}, inside
}

// WaylandPointerState is limited to the coordinates and state visible to this surface.
func WaylandPointerState(window *mygo.Window) (inside, pressed bool) {
	var mask uint32
	_, inside = pointerOnWaylandSurface(window.NativeHandle(), &mask)
	return inside, mask&(7<<8) != 0
}

func PointerOnWaylandSurface(window *mygo.Window) bool {
	_, inside := pointerOnWaylandSurface(window.NativeHandle(), nil)
	return inside
}

type layerShellAPI struct {
	isWindow        func(uintptr) int32
	supported       func() int32
	anchor          func(uintptr, int32, int32)
	layer           func(uintptr, int32)
	zone            func(uintptr, int32)
	keyboardMode    func(uintptr, int32)
	getKeyboardMode func(uintptr) int32
	monitor         func(uintptr, uintptr)
	show            func(uintptr)
}

const (
	layerKeyboardNone      = 0
	layerKeyboardExclusive = 1
)

var layerShell = sync.OnceValue(func() layerShellAPI {
	var api layerShellAPI
	lib, err := purego.Dlopen("libgtk4-layer-shell.so.0", purego.RTLD_NOW|purego.RTLD_LOCAL)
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
		{"gtk_layer_get_keyboard_mode", &api.getKeyboardMode},
		{"gtk_layer_set_monitor", &api.monitor},
	} {
		bindNativeSymbol(lib, method.name, method.fn)
	}
	if gtk := gtk4Window(); gtk != nil {
		api.show = gtk.show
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
	return SupportsLayerOutput() && api.layer != nil && api.zone != nil && gtk4Window() != nil
}

// CenterQuickPaste makes a hidden layer panel open on the compositor's
// active output. Setting its size may previously have pinned a monitor.
func CenterQuickPaste(window *mygo.Window) {
	window.Center()
	if monitor := layerShell().monitor; monitor != nil && IsLayerShell(window) {
		monitor(window.NativeHandle(), 0)
	}
}

// The GTK thread owns one transparent probe per renderer. Destroying a
// short-lived toplevel while AT-SPI is registering its object path can crash
// GTK. Unmap the layer immediately after sampling and reuse its window.
var layerPointerProbe struct {
	window  *mygo.Window
	pending []func(mygo.Point, mygo.Rectangle, bool)
}

// ProbeLayerPointer samples the compositor-selected output without keyboard
// focus. Call on the UI thread. Overlapping requests share one pointer sample.
func ProbeLayerPointer(complete func(mygo.Point, mygo.Rectangle, bool)) bool {
	if !SupportsLayerPointerProbe() {
		return false
	}
	state := &layerPointerProbe
	if len(state.pending) != 0 {
		state.pending = append(state.pending, complete)
		return true
	}
	api := layerShell()
	probe := state.window
	if probe == nil || probe.IsDestroyed() {
		probe = mygo.NewWindow(mygo.WindowOptions{
			Hidden: true, Panel: true, Frameless: true, Transparent: true, DisableShadow: true,
			Content: ui.View(func() {}),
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
		state.window = probe
	}
	state.pending = append(state.pending, complete)
	api.show(probe.NativeHandle())

	deadline := time.Now().Add(120 * time.Millisecond)
	var inspect func()
	inspect = func() {
		var cursor mygo.Point
		var output mygo.Rectangle
		var over bool
		if !probe.IsDestroyed() {
			cursor, over = pointerOnWaylandSurface(probe.NativeHandle(), nil)
			if !over && time.Now().Before(deadline) {
				time.AfterFunc(16*time.Millisecond, func() { mygo.RunOnMain(inspect) })
				return
			}
			output = mygo.Screen.DisplayMatching(probe.Bounds()).Bounds
			cursor.X += output.X
			cursor.Y += output.Y
			probe.Hide()
		}
		callbacks := state.pending
		state.pending = nil
		for _, callback := range callbacks {
			callback(cursor, output, over)
		}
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
	previousKeyboard int32
	selector         bool
	dialogs          int
}

var historyLayerWindows = make(map[*mygo.Window]historyLayerState)

func updateHistoryLayer(window *mygo.Window, state historyLayerState) {
	if window == nil || window.IsDestroyed() {
		delete(historyLayerWindows, window)
		return
	}
	api := layerShell()
	if api.layer == nil || !IsLayerShell(window) {
		return
	}
	previous := historyLayerWindows[window]
	if state == previous {
		return
	}
	handle := window.NativeHandle()
	// Lowering an exclusive layer does not necessarily transfer keyboard
	// focus to a dialog. Yield once, then restore the original mode only
	// when the last dialog has closed.
	if api.keyboardMode != nil && api.getKeyboardMode != nil {
		if previous.dialogs == 0 && state.dialogs > 0 {
			state.previousKeyboard = api.getKeyboardMode(handle)
			api.keyboardMode(handle, layerKeyboardNone)
		} else if previous.dialogs > 0 && state.dialogs == 0 {
			api.keyboardMode(handle, previous.previousKeyboard)
			state.previousKeyboard = 0
		}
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
	api.layer(handle, layer)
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
