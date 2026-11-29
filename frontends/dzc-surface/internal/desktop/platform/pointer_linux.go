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
	isWindow  func(uintptr) int32
	supported func() int32
	anchor    func(uintptr, int32, int32)
}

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
	return api.isWindow != nil && api.anchor != nil && api.supported != nil && api.supported() != 0
}

// CoverLayerOutput lets the compositor choose and size the overlay's output.
// Call before showing a centered, non-activating overlay.
func CoverLayerOutput(window *mygo.Window) bool {
	api := layerShell()
	if api.anchor == nil || !IsLayerShell(window) {
		return false
	}
	handle := window.NativeHandle()
	for edge := range int32(4) {
		api.anchor(handle, edge, 1)
	}
	return true
}

func IsLayerShell(window *mygo.Window) bool {
	if !NativeWayland() || window == nil {
		return false
	}
	check := layerShell().isWindow
	handle := window.NativeHandle()
	return check != nil && handle != 0 && check(handle) != 0
}
