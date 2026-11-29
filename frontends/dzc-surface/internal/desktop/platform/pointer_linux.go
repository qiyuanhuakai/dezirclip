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

var layerShellCheck = sync.OnceValue(func() func(uintptr) int32 {
	lib, err := purego.Dlopen("libgtk-layer-shell.so.0", purego.RTLD_NOW|purego.RTLD_LOCAL)
	if err != nil {
		return nil
	}
	symbol, err := purego.Dlsym(lib, "gtk_layer_is_layer_window")
	if err != nil {
		return nil
	}
	var isLayerWindow func(uintptr) int32
	purego.RegisterFunc(&isLayerWindow, symbol)
	return isLayerWindow
})

func IsLayerShell(window *mygo.Window) bool {
	if !NativeWayland() || window == nil {
		return false
	}
	check := layerShellCheck()
	handle := window.NativeHandle()
	return check != nil && handle != 0 && check(handle) != 0
}
