package main

import (
	"context"
	"errors"
	"strconv"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/internal/desktop/platform"
)

var dockPinned = mygo.NewEvent[bool]("edge-pinned")

type dockSample struct {
	window, monitor mygo.Rectangle
	cursor          mygo.Point
	pressed         bool
	inside          bool
}

// The activation strip is limited to the part of this monitor occupied by the window.
func (s dockSample) strip() mygo.Rectangle {
	w, m := s.window, s.monitor
	left, top := max(w.X, m.X), max(w.Y, m.Y)
	right, bottom := min(w.X+w.Width, m.X+m.Width), min(w.Y+w.Height, m.Y+m.Height)
	if right <= left || bottom <= top {
		return mygo.Rectangle{}
	}
	const thickness = 5
	switch {
	case w.Y <= m.Y+thickness:
		return mygo.Rectangle{X: left, Y: m.Y, Width: right - left, Height: thickness}
	case w.X <= m.X+thickness:
		return mygo.Rectangle{X: m.X, Y: top, Width: thickness, Height: bottom - top}
	case w.X+w.Width >= m.X+m.Width-thickness:
		return mygo.Rectangle{X: m.X + m.Width - thickness, Y: top, Width: thickness, Height: bottom - top}
	}
	return mygo.Rectangle{}
}

func containsPoint(r mygo.Rectangle, p mygo.Point) bool {
	return p.X >= r.X && p.Y >= r.Y && p.X < r.X+r.Width && p.Y < r.Y+r.Height
}

// The main window owns its docking monitor. The resident never polls the cursor.
type edgeDock struct {
	dialogs          atomic.Int32
	ignoreBlur       atomic.Bool
	window           *mygo.Window
	preview          *Preview
	history          *History
	enabled          bool
	stop             chan struct{}
	hidden           bool
	autoPinned       bool
	observeLayerMove bool
	layerSnapped     bool
	strip, monitor   mygo.Rectangle
	parked           mygo.Rectangle
	tab              *mygo.Window
	shown            time.Time
	show             func()
}

func (d *edgeDock) observeWaylandMoves() {
	if layer, ok := any(d.window).(interface{ SetLayerMoveEnded(func()) bool }); ok {
		d.observeLayerMove = layer.SetLayerMoveEnded(d.finishWaylandMove)
	}
}

func (d *edgeDock) finishWaylandMove() {
	if !d.enabled || !d.window.IsVisible() {
		return
	}
	bounds := d.window.Bounds()
	output := mygo.Screen.DisplayMatching(bounds).Bounds
	if output.Width <= 0 || output.Height <= 0 {
		return
	}
	right := output.X + max(0, output.Width-bounds.Width)
	bottom := output.Y + max(0, output.Height-bounds.Height)
	x := min(max(bounds.X, output.X), right)
	y := min(max(bounds.Y, output.Y), bottom)
	const snapDistance = 12
	d.layerSnapped = true
	switch {
	case y-output.Y <= snapDistance:
		y = output.Y
	case x-output.X <= snapDistance:
		x = output.X
	case right-x <= snapDistance:
		x = right
	default:
		d.layerSnapped = false
	}
	if x != bounds.X || y != bounds.Y {
		d.window.SetPosition(x, y)
	}
	d.shown = time.Now()
	d.syncPolling()
}

func (d *edgeDock) configure(enabled bool) {
	d.enabled = enabled && dockingAvailable()
	if !d.enabled {
		d.layerSnapped = false
		if d.hidden && !d.window.IsDestroyed() {
			d.reveal()
		}
	}
	d.syncPolling()
}

func (d *edgeDock) syncPolling() {
	if !d.enabled || d.tab != nil || d.window.IsDestroyed() || (!d.hidden && !d.window.IsVisible()) ||
		(d.observeLayerMove && !d.layerSnapped) {
		if d.stop != nil {
			close(d.stop)
			d.stop = nil
		}
		return
	}
	if d.stop != nil {
		return
	}
	d.shown = time.Now()
	stop := make(chan struct{})
	d.stop = stop
	go func() {
		timer := time.NewTicker(150 * time.Millisecond)
		defer timer.Stop()
		for {
			select {
			case <-stop:
				return
			case <-timer.C:
				mygo.RunOnMain(func() {
					if d.stop == stop && !d.window.IsDestroyed() {
						d.tick()
					}
				})
			}
		}
	}()
}

func (d *edgeDock) reveal() {
	if !d.hidden {
		return
	}
	d.hidden = false
	if d.parked.Width > 0 && d.parked.Height > 0 {
		d.window.SetBounds(d.parked)
	}
	d.history.target.Capture(context.Background())
	d.show()
	d.shown = time.Now()
}

func (d *edgeDock) tick() {
	w := d.window
	if d.dialogs.Load() != 0 || d.ignoreBlur.Load() {
		return
	}
	parkDelay := 800 * time.Millisecond
	if d.observeLayerMove {
		parkDelay = 220 * time.Millisecond
	}
	if !d.hidden && (!w.IsVisible() || w.IsMinimized() || w.IsMaximized() || w.IsFullScreen() ||
		d.preview.window != nil || time.Since(d.shown) < parkDelay) {
		return
	}
	sample, ok := readDockSample(w)
	if !ok || sample.pressed {
		return
	}
	if d.hidden {
		if sample.monitor != d.monitor || containsPoint(d.strip, sample.cursor) {
			d.reveal()
		}
		return
	}
	strip := sample.strip()
	if strip.Width == 0 || sample.inside || !platform.NativeWayland() && containsPoint(sample.window, sample.cursor) {
		return
	}
	if platform.NativeWayland() && !d.showLayerTab(strip, sample.monitor) {
		return
	}
	if !w.IsAlwaysOnTop() {
		w.SetAlwaysOnTop(true)
		d.autoPinned = true
		dockPinned.Emit(w, true)
	}
	d.strip, d.monitor, d.hidden = strip, sample.monitor, true
	d.parked = sample.window
	w.Hide()
}

func (d *edgeDock) closeTab() {
	if d.tab != nil {
		tab := d.tab
		d.tab = nil
		tab.Close()
	}
}

func (d *edgeDock) showLayerTab(strip, monitor mygo.Rectangle) bool {
	const length, thickness = 76, 16
	bounds := strip
	horizontal := strip.Width > strip.Height
	if horizontal {
		bounds.Width, bounds.Height = min(length, strip.Width), thickness
		bounds.X += (strip.Width - bounds.Width) / 2
	} else {
		bounds.Width, bounds.Height = thickness, min(length, strip.Height)
		bounds.Y += (strip.Height - bounds.Height) / 2
		if strip.X != monitor.X {
			bounds.X = monitor.X + monitor.Width - thickness
		}
	}
	d.tab = mygo.NewWindow(mygo.WindowOptions{
		Title: "DezirClip", Hidden: true, Panel: true, Frameless: true, Transparent: true, DisableShadow: true,
		MinWidth: thickness, MinHeight: thickness, Width: bounds.Width, Height: bounds.Height,
		Content: ui.View(func(c *ui.Context) {
			width, height := c.Size()
			hit := ui.Box(c.Key("edge-tab")).Size(width, height)
			if hit.Hovered() || hit.Clicked() {
				mygo.RunOnMain(d.reveal)
			}
			markerW, markerH := width-24, float32(5)
			if !horizontal {
				markerW, markerH = 5, height-24
			}
			ui.Box(c.Key("edge-marker")).Absolute().Left((width-markerW)/2).Top((height-markerH)/2).
				Size(max(1, markerW), max(1, markerH)).Radius(3).
				Background(ui.Color{R: 36, G: 94, B: 181, A: 200}).PassThrough()
		}),
	})
	if !platform.IsLayerShell(d.tab) {
		d.closeTab()
		return false
	}
	_ = d.tab.SetBackgroundColor("#00000000")
	platform.RemapLayerTab(d.tab, bounds)
	return true
}

func (s *DesktopShell) SetEdgeDocking(ctx context.Context, enabled bool, epoch uint64) error {
	w := mygo.CallerWindow(ctx)
	if w == nil || (enabled && !dockingAvailable()) {
		return errors.New("EdgeDockingUnavailable")
	}
	if err := (&Library{s.dock.history.actions}).SetSetting(ctx, "app.edge_docking", strconv.FormatBool(enabled), epoch); err != nil {
		return err
	}
	mygo.RunOnMain(func() {
		if !w.IsDestroyed() {
			s.dock.configure(enabled)
		}
	})
	return nil
}
