package windowappearance

import (
	"log"
	"unsafe"

	"github.com/egoist/mygo"
	"golang.org/x/sys/windows"
)

const (
	useHostBackdropBrush = 17 // DWMWA_USE_HOSTBACKDROPBRUSH
	gwlStyle             = ^uintptr(15)
	clipChildren         = 0x02000000 // WS_CLIPCHILDREN
)

var (
	user        = windows.NewLazySystemDLL("user32.dll")
	clientRect  = user.NewProc("GetClientRect")
	windowDPI   = user.NewProc("GetDpiForWindow")
	windowStyle = user.NewProc("GetWindowLongW")
	setStyle    = user.NewProc("SetWindowLongW")
	setPos      = user.NewProc("SetWindowPos")
	// All access is serialized by the MyGo UI thread.
	backdrops = make(map[*mygo.Window]*hostBackdrop)
)

type hostBackdrop struct {
	hwnd                              windows.HWND
	frame                             Frame
	compositor, target, visual, shape *winObject
	size, clipSize, corners           setVector
	offResize, offClose               func()
	restoreClip                       bool
}

// MyGo composites into a child HWND covering the entire client area.
// WS_CLIPCHILDREN would punch that whole area out of the lower visual.
// Leave sizing, activation, z-order and all other style bits alone.
func (b *hostBackdrop) clipChild(enabled bool) error {
	hwnd := uintptr(b.hwnd)
	flags, _, err := windowStyle.Call(hwnd, gwlStyle)
	if flags == 0 {
		return err
	}
	if (flags&clipChildren != 0) == enabled {
		return nil
	}
	previous, _, err := setStyle.Call(hwnd, gwlStyle, flags^clipChildren)
	if previous == 0 {
		return err
	}
	b.restoreClip = !enabled
	// SWP_FRAMECHANGED | NOMOVE | NOSIZE | NOZORDER | NOACTIVATE.
	if ok, _, err := setPos.Call(hwnd, 0, 0, 0, 0, 0, 0x37); ok == 0 {
		return err
	}
	return nil
}

func (b *hostBackdrop) close() {
	if b.offResize != nil {
		b.offResize()
	}
	if b.offClose != nil {
		b.offClose()
	}
	if b.target != nil {
		_ = b.target.set("SetRoot", 7, nil)
		b.target.close()
	}
	b.shape.release()
	b.visual.release()
	b.compositor.close()
	if !windows.IsWindow(b.hwnd) {
		return
	}
	if b.restoreClip {
		_ = b.clipChild(true)
	}
	disabled := uint32(0)
	_ = windows.DwmSetWindowAttribute(b.hwnd, useHostBackdropBrush, unsafe.Pointer(&disabled), 4)
}

func (b *hostBackdrop) resize() error {
	var r windows.Rect
	if ok, _, err := clientRect.Call(uintptr(b.hwnd), uintptr(unsafe.Pointer(&r))); ok == 0 {
		return err
	}
	dpi, _, _ := windowDPI.Call(uintptr(b.hwnd))
	dim := vector2{float32(r.Right), float32(r.Bottom)}
	radius := min(b.frame.Radius*float32(dpi)/96, dim.X/2, dim.Y/2)
	if err := checkHR("Clip.Size", uintptr(b.clipSize(b.shape, dim))); err != nil {
		return err
	}
	if err := checkHR("Clip.CornerRadius", uintptr(b.corners(b.shape, vector2{radius, radius}))); err != nil {
		return err
	}
	return checkHR("Visual.Size", uintptr(b.size(b.visual, dim)))
}

func (b *hostBackdrop) open() (err error) {
	if err = b.clipChild(false); err != nil {
		return err
	}
	enabled := uint32(1)
	if err = windows.DwmSetWindowAttribute(b.hwnd, useHostBackdropBrush, unsafe.Pointer(&enabled), 4); err != nil {
		return err
	}
	if b.compositor, err = newCompositor(); err != nil {
		return err
	}
	if b.target, err = b.compositor.target(b.hwnd); err != nil {
		return err
	}
	if b.visual, err = b.compositor.hostVisual(); err != nil {
		return err
	}
	if b.shape, err = b.compositor.roundedClip(b.visual); err != nil {
		return err
	}
	b.size, b.clipSize, b.corners = b.visual.setter(36), b.shape.setter(11), b.shape.setter(7)
	if err = b.resize(); err != nil {
		return err
	}
	return b.target.set("SetRoot", 7, b.visual)
}

func bindBackdrop(w *mygo.Window, frame Frame) {
	mygo.RunOnMain(func() {
		if previous := backdrops[w]; previous != nil {
			if previous.frame.SameGeometry(frame) {
				return
			}
			delete(backdrops, w)
			previous.close()
		}
		if !frame.HostBrush() || (frame.Kind == Blur && frame.Sigma <= 0) || windows.RtlGetVersion().BuildNumber < 22000 || w.IsDestroyed() {
			return
		}
		// A compositor does not need to retain the component recipe.
		frame.skin = nil
		b := &hostBackdrop{hwnd: windows.HWND(w.NativeHandle()), frame: frame}
		if err := b.open(); err != nil {
			b.close()
			log.Printf("window backdrop unavailable: %v", err)
			return
		}
		backdrops[w] = b
		b.offResize = w.OnResize(func() {
			if err := b.resize(); err != nil {
				log.Printf("resize window backdrop: %v", err)
			}
		})
		b.offClose = w.OnClosed(func() {
			delete(backdrops, w)
			b.close()
		})
	})
}
