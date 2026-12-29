package windowappearance

import (
	"image"
	"math"
	"slices"
	"time"
	"unsafe"

	"github.com/egoist/mygo"
	"golang.org/x/sys/windows"
)

var (
	lensDWM        = windows.NewLazySystemDLL("dwmapi.dll")
	lensRegister   = lensDWM.NewProc("DwmRegisterThumbnail")
	lensUnregister = lensDWM.NewProc("DwmUnregisterThumbnail")
	lensUpdate     = lensDWM.NewProc("DwmUpdateThumbnailProperties")
	lensSize       = lensDWM.NewProc("DwmQueryThumbnailSourceSize")
	lensAttribute  = lensDWM.NewProc("DwmGetWindowAttribute")
	lensNext       = user.NewProc("GetWindow")
	lensVisible    = user.NewProc("IsWindowVisible")
	lensIconic     = user.NewProc("IsIconic")
	lensBounds     = user.NewProc("GetWindowRect")
	lensOrigin     = user.NewProc("ClientToScreen")
	lensCreate     = user.NewProc("CreateWindowExW")
	lensDestroy    = user.NewProc("DestroyWindow")
	lensOwner      = user.NewProc("GetWindowThreadProcessId")
)

type desktopLens struct {
	b          *hostBackdrop
	layer      uintptr
	handles    []uintptr
	last       []lensSource
	area       image.Rectangle
	off        []func()
	timer      *time.Timer
	generation uint64
	suspended  bool
	moving     bool
	lastMove   time.Time
}

func SetRefraction(w *mygo.Window, on bool) {
	mygo.RunOnMain(func() {
		if b := backdrops[w]; b != nil && b.frame.Kind == LiquidGlass {
			b.enableLens(w, on)
		}
	})
}
func (b *hostBackdrop) enableLens(w *mygo.Window, on bool) {
	if (b.lens != nil) == on {
		return
	}
	if !on {
		b.lens.close()
		b.lens = nil
		return
	}
	l := &desktopLens{b: b}
	b.lens = l
	l.off = []func(){
		w.OnHide(func() { l.suspended = true; l.cancel(); l.clear() }),
		w.OnShow(func() { l.suspended = false; l.deferDraw() }),
		w.OnMove(l.deferDraw), w.OnResize(l.deferDraw),
	}
	l.deferDraw()
}

func (l *desktopLens) cancel() {
	l.generation++
	if l.timer != nil {
		l.timer.Stop()
		l.timer = nil
	}
}
func (l *desktopLens) close() {
	l.cancel()
	for _, off := range l.off {
		off()
	}
	l.clear()
}
func (l *desktopLens) clear() {
	l.moving = false
	if l.layer != 0 {
		setPos.Call(l.layer, 0, 0, 0, 0, 0, 0x97)
		for _, h := range l.handles {
			lensUnregister.Call(h)
		}
		lensDestroy.Call(l.layer)
	}
	l.layer = 0
	l.handles = nil
	l.last = nil
}
func (l *desktopLens) deferDraw() {
	if l.suspended {
		return
	}
	l.lastMove = time.Now()
	if l.moving {
		return
	}
	l.moving = true
	l.cancel()
	// The first move only unmaps the layer. Neither DWM registration nor
	// thumbnail destruction runs inside the repeated position callbacks.
	if l.layer != 0 {
		setPos.Call(l.layer, 0, 0, 0, 0, 0, 0x97)
	}
	l.schedule(120 * time.Millisecond)
}
func (l *desktopLens) schedule(delay time.Duration) {
	generation := l.generation
	l.timer = time.AfterFunc(delay, func() {
		mygo.RunOnMain(func() {
			if generation != l.generation || l.b.lens != l || l.suspended {
				return
			}
			l.timer = nil
			if l.moving {
				if wait := 120*time.Millisecond - time.Since(l.lastMove); wait > 0 {
					l.schedule(wait)
					return
				}
				l.clear()
			}
			l.draw()
		})
	})
}
func visibleForLens(id uintptr) bool {
	if v, _, _ := lensVisible.Call(id); v == 0 {
		return false
	}
	if minimized, _, _ := lensIconic.Call(id); minimized != 0 {
		return false
	}
	var cloaked uint32
	lensAttribute.Call(id, 14, uintptr(unsafe.Pointer(&cloaked)), 4)
	return cloaked == 0
}
func lensRect(r windows.Rect) image.Rectangle {
	return image.Rect(int(r.Left), int(r.Top), int(r.Right), int(r.Bottom))
}
func asWinRect(r image.Rectangle) windows.Rect {
	return windows.Rect{Left: int32(r.Min.X), Top: int32(r.Min.Y), Right: int32(r.Max.X), Bottom: int32(r.Max.Y)}
}

func eligibleLensSource(pid uint32, flags uintptr) bool {
	// WS_EX_NOREDIRECTIONBITMAP also occurs on the Windows 11 desktop
	// and DirectComposition windows. Let DWM decide thumbnail support.
	const layered, transparent = 0x80000, 0x20
	return pid != 0 && pid != windows.GetCurrentProcessId() && flags&(layered|transparent) == 0
}

func (l *desktopLens) sources(area image.Rectangle) []lensSource {
	id := uintptr(l.b.hwnd)
	var sources []lensSource
	// GW_HWNDNEXT includes hidden utility windows. Explorer's desktop can be
	// hundreds of entries down. Bound traversal independently of tile count.
	for count := 0; count < 4096; count++ {
		id, _, _ = lensNext.Call(id, 2) // GW_HWNDNEXT, front to back
		if id == 0 {
			break
		}
		if id == l.layer || !visibleForLens(id) {
			continue
		}
		var r windows.Rect
		// The thumbnail excludes the invisible resize hit area on Windows 11.
		if hr, _, _ := lensAttribute.Call(id, 9, uintptr(unsafe.Pointer(&r)), unsafe.Sizeof(r)); int32(hr) < 0 {
			if ok, _, _ := lensBounds.Call(id, uintptr(unsafe.Pointer(&r))); ok == 0 {
				return nil
			}
		}
		rect := lensRect(r)
		if !rect.Overlaps(area) {
			continue
		}
		flags, _, _ := windowStyle.Call(id, ^uintptr(19))
		var pid uint32
		lensOwner.Call(id, uintptr(unsafe.Pointer(&pid)))
		// Unsupported sources still occlude all windows behind them.
		sources = append(sources, lensSource{id, rect.Sub(area.Min), eligibleLensSource(pid, flags)})
		if area.In(rect) || len(sources) >= 8 {
			break
		}
	}
	return sources
}
func (l *desktopLens) draw() {
	host := uintptr(l.b.hwnd)
	if !visibleForLens(host) || l.b.opacity == 0 {
		l.clear()
		l.schedule(500 * time.Millisecond)
		return
	}
	var r windows.Rect
	var origin struct{ X, Y int32 }
	if ok, _, _ := clientRect.Call(host, uintptr(unsafe.Pointer(&r))); ok == 0 {
		l.clear()
		return
	}
	if ok, _, _ := lensOrigin.Call(host, uintptr(unsafe.Pointer(&origin))); ok == 0 {
		l.clear()
		return
	}
	area := lensRect(r).Add(image.Pt(int(origin.X), int(origin.Y)))
	sources := l.sources(area)
	// DWM maintains live content. Only geometry and stacking need refreshing.
	l.schedule(180 * time.Millisecond)
	next, _, _ := lensNext.Call(host, 2)
	if area == l.area && slices.Equal(l.last, sources) && (l.layer == 0 || next == l.layer) {
		return
	}
	// Don't rebuild the whole set on each tick of another window's drag.
	// Skip one sample when the stack changes under a stationary panel.
	if l.layer != 0 && area == l.area && !slices.Equal(l.last, sources) {
		l.clear()
		return
	}
	l.clear()
	l.area, l.last = area, sources
	dpi, _, _ := windowDPI.Call(host)
	scale := float64(dpi) / 96
	strips := lensStrips(area.Size(), int(math.Ceil(float64(l.b.frame.Radius)*scale)), scale)
	tiles := lensTiles(strips, sources)
	if len(tiles) == 0 {
		return
	}
	class, _ := windows.UTF16PtrFromString("STATIC")
	// Disabled, non-activating, click-through tool window, no backing bitmap.
	l.layer, _, _ = lensCreate.Call(0x082000a0, uintptr(unsafe.Pointer(class)), 0, 0x88000000, uintptr(area.Min.X), uintptr(area.Min.Y), uintptr(area.Dx()), uintptr(area.Dy()), 0, 0, 0, 0)
	if l.layer == 0 {
		return
	}
	sizes := map[uintptr]image.Point{}
	for _, source := range sources {
		sizes[source.id] = source.rect.Size()
	}
	for _, tile := range tiles {
		// A refused or mismatched thumbnail must not tear down other
		// windows' edges. Do not re-plan tiles through this occluder.
		if size, ok := sizes[tile.source]; ok && !l.attach(tile, size) {
			delete(sizes, tile.source)
		}
	}
	if len(l.handles) == 0 {
		l.clear()
		l.area, l.last = area, sources
		return
	}
	if ok, _, _ := setPos.Call(l.layer, host, 0, 0, 0, 0, 0x53); ok == 0 {
		l.clear()
	}
}
func (l *desktopLens) attach(tile lensTile, size image.Point) bool {
	var h uintptr
	hr, _, _ := lensRegister.Call(l.layer, tile.source, uintptr(unsafe.Pointer(&h)))
	if int32(hr) < 0 {
		return false
	}
	var dim struct{ W, H int32 }
	if hr, _, _ := lensSize.Call(h, uintptr(unsafe.Pointer(&dim))); int32(hr) < 0 {
		lensUnregister.Call(h)
		return false
	}
	if size != image.Pt(int(dim.W), int(dim.H)) {
		// Some frames include the invisible resize margin. Only accept a
		// second exact match, with the source origin corrected accordingly.
		var outer, inner windows.Rect
		ok, _, _ := lensBounds.Call(tile.source, uintptr(unsafe.Pointer(&outer)))
		hr, _, _ := lensAttribute.Call(tile.source, 9, uintptr(unsafe.Pointer(&inner)), unsafe.Sizeof(inner))
		if ok == 0 || int32(hr) < 0 || lensRect(inner).Size() != size || lensRect(outer).Size() != image.Pt(int(dim.W), int(dim.H)) || !lensRect(inner).In(lensRect(outer)) {
			lensUnregister.Call(h)
			return false
		}
		tile.src = tile.src.Add(lensRect(inner).Min.Sub(lensRect(outer).Min))
	}
	props := struct {
		flags           uint32
		dst, src        windows.Rect
		alpha           byte
		visible, client int32
	}{31, asWinRect(tile.dst), asWinRect(tile.src), tile.alpha, 1, 0}
	hr, _, _ = lensUpdate.Call(h, uintptr(unsafe.Pointer(&props)))
	if int32(hr) < 0 {
		lensUnregister.Call(h)
		return false
	}
	l.handles = append(l.handles, h)
	return true
}
