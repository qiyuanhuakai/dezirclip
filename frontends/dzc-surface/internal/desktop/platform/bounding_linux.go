package platform

import (
	"sync"

	"github.com/ebitengine/purego"
	"github.com/egoist/mygo"
)

// X Shape takes physical pixels. Only the bounding shape is changed here.
// GTK continues to own the separate input shape and Wayland regions.
type xRectangle struct {
	X, Y          int16
	Width, Height uint16
}

func xRectangles(runs []mygo.Rectangle, scale int) []xRectangle {
	if len(runs) == 0 || len(runs) > 16384 || scale < 1 || scale > 16 {
		return nil
	}
	out := make([]xRectangle, 0, len(runs))
	for _, r := range runs {
		if r.X < 0 || r.Y < 0 || r.Width < 1 || r.Height < 1 ||
			r.X > 32767/scale || r.Y > 32767/scale || r.Width > 65535/scale || r.Height > 65535/scale {
			return nil
		}
		out = append(out, xRectangle{int16(r.X * scale), int16(r.Y * scale), uint16(r.Width * scale), uint16(r.Height * scale)})
	}
	return out
}

type xShapeAPI struct {
	composited func(uintptr) int32
	query      func(uintptr, *int32, *int32) int32
	rectangles func(uintptr, uint64, int32, int32, int32, *xRectangle, int32, int32, int32)
	mask       func(uintptr, uint64, int32, int32, int32, uint64, int32)
}

var xShape = sync.OnceValue(func() *xShapeAPI {
	gtk, x11 := gtk4Window(), x11Gdk()
	if gtk == nil || x11 == nil {
		return nil
	}
	display, _ := x11.connection(gtk.defaultDisplay())
	if display == 0 {
		return nil
	}
	lib, err := purego.Dlopen("libXext.so.6", purego.RTLD_NOW|purego.RTLD_LOCAL)
	if err != nil {
		return nil
	}
	var api xShapeAPI
	var event, code int32
	if !bindNativeSymbol(gtk4Library(), "gdk_display_is_composited", &api.composited) ||
		!bindNativeSymbols(lib,
			nativeBinding{"XShapeQueryExtension", &api.query},
			nativeBinding{"XShapeCombineRectangles", &api.rectangles},
			nativeBinding{"XShapeCombineMask", &api.mask}) ||
		api.query(display, &event, &code) == 0 {
		return nil
	}
	return &api
})

// SetFallbackShape makes the space outside a frameless window disappear
// on non-composited X11. On a composited desktop keep the antialiased alpha.
func SetFallbackShape(w *mygo.Window, build func() []mygo.Rectangle) {
	if w == nil || w.IsDestroyed() || NativeWayland() {
		return
	}
	handle := w.NativeHandle()
	if handle == 0 {
		return
	}
	shape := xShape()
	if shape == nil {
		return
	}
	gtk, x11 := gtk4Window(), x11Gdk()
	surface := gtk.nativeSurface(handle)
	if surface == 0 {
		return
	}
	display := gtk.surfaceDisplay(surface)
	conn, _ := x11.connection(display)
	if conn == 0 || shape.composited(display) != 0 {
		return
	}
	id := x11.xid(surface)
	if id == 0 {
		return
	}
	const bounding, replace, unsorted = 0, 0, 0
	rects := xRectangles(build(), int(gtk.surfaceScale(surface)))
	if len(rects) == 0 {
		// Clear a previous ring or contour on a reused rectangular window.
		shape.mask(conn, id, bounding, 0, 0, 0, replace)
		return
	}
	shape.rectangles(conn, id, bounding, 0, 0, &rects[0], int32(len(rects)), replace, unsorted)
}
