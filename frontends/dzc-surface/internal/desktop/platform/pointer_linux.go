package platform

import (
	"sync"

	"github.com/ebitengine/purego"
	"github.com/egoist/mygo"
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

func PrimaryPointerDown() bool {
	_, mask, _ := RootPointer()
	return mask&(1<<8) != 0
}

type layerShellAPI struct {
	isWindow     func(uintptr) int32
	supported    func() int32
	anchor       func(uintptr, int32, int32)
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

// CenterQuickPaste makes a hidden layer panel open on the compositor's
// active output. Setting its size may previously have pinned a monitor.
func CenterQuickPaste(window *mygo.Window) {
	window.Center()
	if monitor := layerShell().monitor; monitor != nil && IsLayerShell(window) {
		monitor(window.NativeHandle(), 0)
	}
}

// ShowLayerOutputWithoutInput maps a visual overlay across the compositor's
// selected output with both keyboard and pointer input disabled.
func ShowLayerOutputWithoutInput(window *mygo.Window) bool {
	api := layerShell()
	if api.anchor == nil || api.keyboardMode == nil || api.show == nil || !IsLayerShell(window) {
		return false
	}
	handle := window.NativeHandle()
	for edge := range int32(4) {
		api.anchor(handle, edge, 1)
	}
	api.keyboardMode(handle, layerKeyboardNone)
	window.SetIgnoreMouseEvents(true)
	// MyGo's ShowInactive switches layer windows to on-demand keyboard
	// focus, which KWin can grant on map. Map the configured GTK window.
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

func IsLayerShell(window *mygo.Window) bool {
	if !NativeWayland() || window == nil {
		return false
	}
	check := layerShell().isWindow
	handle := window.NativeHandle()
	return check != nil && handle != 0 && check(handle) != 0
}
