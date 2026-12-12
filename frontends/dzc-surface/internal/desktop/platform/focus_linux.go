package platform

import (
	"sync"
	"unsafe"

	"github.com/egoist/mygo"
)

func TrayOwnsFocus() bool { return false }

var x11InputFocus = sync.OnceValue(func() func(uintptr, *uint64, *int32) int32 {
	var get func(uintptr, *uint64, *int32) int32
	if !bindNativeSymbols(x11Library(), nativeBinding{"XGetInputFocus", &get}) {
		return nil
	}
	return get
})

// The X11 keyboard destination can be a child of _NET_ACTIVE_WINDOW.
// Match the exact XID observed by the Host, even for nested editors.
func ExternalForeground(w *mygo.Window) uintptr {
	var focus uint64
	mygo.RunOnMain(func() {
		gtk, x11, get := gtk4Window(), x11Gdk(), x11InputFocus()
		if w == nil || w.IsDestroyed() || gtk == nil || x11 == nil || get == nil {
			return
		}
		surface := gtk.nativeSurface(w.NativeHandle())
		if surface == 0 {
			return
		}
		connection, root := x11.connection(gtk.surfaceDisplay(surface))
		var revert int32
		if connection == 0 || get(connection, &focus, &revert) == 0 || focus <= 1 || focus == root || focus == x11.xid(surface) {
			focus = 0
		}
	})
	return uintptr(focus)
}

// A resident's X11 keyboard grab temporarily clears the renderer's GTK
// active flag. The window manager's active window remains stable.
var x11MainActive = sync.OnceValue(func() func(uintptr) (bool, bool) {
	gtk, x11 := gtk4Window(), x11Gdk()
	if gtk == nil || x11 == nil {
		return nil
	}
	var atom func(uintptr, string, int32) uint64
	var property func(uintptr, uint64, uint64, int64, int64, int32, uint64, *uint64, *int32, *uint64, *uint64, *uintptr) int32
	var free func(uintptr) int32
	if !bindNativeSymbols(x11Library(),
		nativeBinding{"XInternAtom", &atom},
		nativeBinding{"XGetWindowProperty", &property},
		nativeBinding{"XFree", &free},
	) {
		return nil
	}
	return func(handle uintptr) (bool, bool) {
		if handle == 0 {
			return false, false
		}
		surface := gtk.nativeSurface(handle)
		if surface == 0 {
			return false, false
		}
		connection, root := x11.connection(gtk.surfaceDisplay(surface))
		if connection == 0 || root == 0 {
			return false, false
		}
		propertyName := atom(connection, "_NET_ACTIVE_WINDOW", 1)
		if propertyName == 0 {
			return false, false
		}
		const windowType = 33
		var actualType, count, remaining uint64
		var format int32
		var value uintptr
		status := property(connection, root, propertyName, 0, 1, 0, windowType, &actualType, &format, &count, &remaining, &value)
		if value != 0 {
			defer free(value)
		}
		if status != 0 || actualType != windowType || format != 32 || count != 1 || value == 0 {
			return false, false
		}
		// The format-32 property uses native unsigned long slots in Xlib.
		return *(*uint64)(unsafe.Pointer(value)) == x11.xid(surface), true
	}
})

// WindowFocused reports whether this window owns the foreground interaction.
func WindowFocused(w *mygo.Window) bool {
	focused := false
	mygo.RunOnMain(func() {
		if w == nil || w.IsDestroyed() || !w.IsVisible() {
			return
		}
		if query := x11MainActive(); query != nil {
			if active, supported := query(w.NativeHandle()); supported {
				focused = active
				return
			}
		}
		focused = w.IsFocused()
	})
	return focused
}
