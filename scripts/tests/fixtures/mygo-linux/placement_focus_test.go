package linux

import (
	"testing"

	"github.com/egoist/mygo/internal/platform"
)

func stubGTK[T any](t *testing.T, target *T, value T) {
	old := *target
	*target = value
	t.Cleanup(func() { *target = old })
}

func TestDezirClipLayerRoundTrip(t *testing.T) {
	const left, right ptr = 1, 2
	stubGTK(t, &gdkDisplayGetDefault, func() ptr { return 10 })
	stubGTK(t, &gdkDisplayGetMonitors, func(ptr) ptr { return 11 })
	stubGTK(t, &gListModelGetNItems, func(ptr) uint32 { return 2 })
	stubGTK(t, &gListModelGetItem, func(_ ptr, i uint32) ptr { return left + ptr(i) })
	stubGTK(t, &gObjectUnref, func(ptr) {})
	stubGTK(t, &gdkMonitorGetGeometry, func(m ptr, r *gdkRectangle) {
		*r = gdkRectangle{X: int32(m-left) * 1280, Width: 1280, Height: 720}
	})
	// Both requests precede the compositor's next output notification.
	stubGTK(t, &gtkWidgetGetNative, func(w ptr) ptr { return w })
	stubGTK(t, &gtkNativeGetSurface, func(ptr) ptr { return 12 })
	stubGTK(t, &gtkWidgetGetMapped, func(ptr) bool { return true })
	stubGTK(t, &gdkDisplayGetMonitorAtSurface, func(ptr, ptr) ptr { return left })
	output := left
	var margin int32
	stubGTK(t, &gtkLayerSetMonitor, func(_, m ptr) { output = m })
	stubGTK(t, &gtkLayerSetAnchor, func(ptr, int32, bool) {})
	stubGTK(t, &gtkLayerSetMargin, func(_ ptr, edge, n int32) {
		if edge == edgeLeft {
			margin = n
		}
	})
	w := &window{win: 42}
	w.placeLayer(1300, 180)
	if output != right || margin != 20 {
		t.Fatalf("outbound output=%d margin=%d", output, margin)
	}
	w.placeLayer(200, 180)
	if output != left || margin != 200 {
		t.Fatalf("return output=%d margin=%d", output, margin)
	}
}

func TestDezirClipPopoverFocus(t *testing.T) {
	const root, popup, other ptr = 1, 2, 3
	for _, tc := range []struct {
		name        string
		root, owner ptr
		clear       bool
	}{
		{"inside", root, popup, true},
		{"parent", root, root, false},
		{"nested", root, other, false},
		{"unfocused", root, 0, false},
		{"detached", 0, popup, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := &window{b: &Backend{}, win: popup, popover: true, opts: &platform.WindowOptions{}}
			var hidden, cleared, removed bool
			stubGTK(t, &gtkPopoverPopdown, func(ptr) { hidden = true })
			stubGTK(t, &gtkWidgetGetRoot, func(ptr) ptr { return tc.root })
			stubGTK(t, &gtkWindowGetFocus, func(r ptr) ptr {
				if r != root || !hidden {
					t.Fatal("focus queried before popdown or without a window")
				}
				if tc.owner == 0 {
					return 0
				}
				return 42 // Focused child, distinct from the native that owns it.
			})
			stubGTK(t, &gtkWidgetGetNative, func(f ptr) ptr {
				if f != 42 {
					t.Fatal("queried native of the wrong widget")
				}
				return tc.owner
			})
			stubGTK(t, &gtkWindowSetFocus, func(r, f ptr) {
				if r != root || f != 0 || removed || cleared {
					t.Fatal("unexpected focus change")
				}
				cleared = true
			})
			stubGTK(t, &gtkWidgetUnparent, func(p ptr) {
				if p != popup || !hidden || removed || cleared != tc.clear {
					t.Fatalf("before unparent hidden=%v cleared=%v removed=%v", hidden, cleared, removed)
				}
				removed, w.closed = true, true
			})
			w.closePopover()
			if !removed {
				t.Fatal("popover still parented")
			}
		})
	}
}
