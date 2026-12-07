package platform

import (
	"sync"

	"github.com/ebitengine/purego"
)

var gtk4Library = sync.OnceValue(func() uintptr {
	lib, _ := purego.Dlopen("libgtk-4.so.1", purego.RTLD_NOW|purego.RTLD_LOCAL)
	return lib
})

var x11Library = sync.OnceValue(func() uintptr {
	lib, _ := purego.Dlopen("libX11.so.6", purego.RTLD_NOW|purego.RTLD_LOCAL)
	return lib
})

type nativeBinding struct {
	name     string
	function any
}

func bindNativeSymbol(library uintptr, name string, function any) bool {
	if library == 0 {
		return false
	}
	address, err := purego.Dlsym(library, name)
	if err != nil {
		return false
	}
	purego.RegisterFunc(function, address)
	return true
}

func bindNativeSymbols(library uintptr, bindings ...nativeBinding) bool {
	for _, binding := range bindings {
		if !bindNativeSymbol(library, binding.name, binding.function) {
			return false
		}
	}
	return true
}

type gtkWindowAPI struct {
	defaultDisplay           func() uintptr
	nativeSurface            func(uintptr) uintptr
	surfaceDisplay           func(uintptr) uintptr
	surfaceScale             func(uintptr) int32
	defaultSeat, seatPointer func(uintptr) uintptr
	devicePosition           func(uintptr, uintptr, *float64, *float64, *uint32) bool
	show                     func(uintptr)
}

var gtk4Window = sync.OnceValue(func() *gtkWindowAPI {
	var api gtkWindowAPI
	if !bindNativeSymbols(gtk4Library(),
		nativeBinding{"gdk_display_get_default", &api.defaultDisplay},
		nativeBinding{"gtk_native_get_surface", &api.nativeSurface},
		nativeBinding{"gdk_surface_get_display", &api.surfaceDisplay},
		nativeBinding{"gdk_surface_get_scale_factor", &api.surfaceScale},
		nativeBinding{"gdk_display_get_default_seat", &api.defaultSeat},
		nativeBinding{"gdk_seat_get_pointer", &api.seatPointer},
		nativeBinding{"gdk_surface_get_device_position", &api.devicePosition},
		nativeBinding{"gtk_widget_show", &api.show},
	) {
		return nil
	}
	return &api
})

type x11GdkAPI struct {
	displayType    func() uintptr
	isType         func(uintptr, uintptr) int32
	xDisplay       func(uintptr) uintptr
	xRoot          func(uintptr) uint64
	xid            func(uintptr) uint64
	primaryMonitor func(uintptr) uintptr
	monitorScale   func(uintptr) int32
}

var x11Gdk = sync.OnceValue(func() *x11GdkAPI {
	var api x11GdkAPI
	if !bindNativeSymbols(gtk4Library(),
		nativeBinding{"gdk_x11_display_get_type", &api.displayType},
		nativeBinding{"g_type_check_instance_is_a", &api.isType},
		nativeBinding{"gdk_x11_display_get_xdisplay", &api.xDisplay},
		nativeBinding{"gdk_x11_display_get_xrootwindow", &api.xRoot},
		nativeBinding{"gdk_x11_surface_get_xid", &api.xid},
		nativeBinding{"gdk_x11_display_get_primary_monitor", &api.primaryMonitor},
		nativeBinding{"gdk_monitor_get_scale_factor", &api.monitorScale},
	) {
		return nil
	}
	return &api
})

func (api *x11GdkAPI) connection(display uintptr) (uintptr, uint64) {
	if api == nil || display == 0 || api.isType(display, api.displayType()) == 0 {
		return 0, 0
	}
	return api.xDisplay(display), api.xRoot(display)
}
