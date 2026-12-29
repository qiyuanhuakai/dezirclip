package screenshot

import (
	"context"
	"github.com/MoeForge/moego/json"
	"errors"
	"log"
	"math"
	"runtime/debug"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/dezirclip/clients/go/client"
	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/screencapture"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/internal/desktop/platform"
)

type Selector struct {
	diagnostic     func(string, error)
	regionLayer    func(bool)
	shortcutFailed func()
	record         func(string) bool
	window         *mygo.Window
	feedback       *mygo.Window
	stopping       bool
	capabilities   screencapture.Capabilities
	canPreview     bool
	owner          *client.Client
	session        *selection
	selections     screencapture.Selections
	hotkeys        map[bool]string
}

// A selection owns one private IPC connection and one frozen monitor image.
type selection struct {
	ready      func(error)
	request    *screencapture.Selection
	portal     bool
	capture    *screencapture.Session
	ctx        context.Context
	bitmap     *ui.Bitmap
	cancel     context.CancelFunc
	start, end ui.Point
	dragging   bool
	started    time.Time
	foreground bool
}

func (s *Selector) SetShortcutRecorder(record func(string) bool) { s.record = record }

func (s *Selector) SetDiagnostic(record func(string, error)) { s.diagnostic = record }

func (s *Selector) SetRegionLayerListener(listener func(bool)) { s.regionLayer = listener }

func (s *Selector) SetShortcutFailureListener(listener func()) { s.shortcutFailed = listener }

func (s *Selector) RegionLayerActive() bool {
	return s.session != nil && s.session.foreground
}

func (s *Selector) HasShortcut() bool { return len(s.hotkeys) != 0 }

func New(owner *client.Client) *Selector {
	s := &Selector{owner: owner, hotkeys: make(map[bool]string)}
	var caps protocol.CapabilityReport
	if err := owner.DesktopCall(context.Background(), protocol.MethodCapabilities, protocol.EmptyParams{}, "CapabilityReport", &caps); err != nil {
		return s
	}
	s.capabilities = screencapture.FromMethods(caps.Methods)
	if !s.capabilities.Available {
		return s
	}
	var features struct {
		ScreenshotPreview bool `json:"screenshot_preview"`
	}
	if json.Unmarshal(caps.Platform, &features) == nil {
		s.canPreview = features.ScreenshotPreview
	}
	s.Refresh()
	mygo.App.OnBeforeQuit(func(*mygo.QuitEvent) {
		s.stopping = true
		s.ClearShortcuts()
		s.ClearFeedback()
		s.clear()
	})
	return s
}

func (s *Selector) prepareWindow(layer bool, shot *selection) {
	window := mygo.NewWindow(mygo.WindowOptions{Title: "DezirClip 截图", Hidden: true, Frameless: true, SkipTaskbar: layer, AlwaysOnTop: layer, Width: 1, Height: 1,
		Content: ui.View(func() { s.draw(shot) })})
	s.window = window
	window.OnClose(func(e *mygo.CloseEvent) {
		if !s.stopping && s.window == window && s.selections.Current(shot.request) {
			e.PreventDefault()
			s.clear()
		}
	})
	if !layer {
		window.SetAlwaysOnTop(true)
	}
}

func (s *Selector) preferences() (protocol.ScreenPreferences, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	host, err := s.owner.DesktopConnection(ctx)
	if err != nil {
		return protocol.ScreenPreferences{}, err
	}
	defer host.Close()
	return screencapture.Preferences(ctx, host)
}

func (s *Selector) ClearShortcuts() {
	for _, key := range s.hotkeys {
		platform.UnregisterShortcut(key)
	}
	clear(s.hotkeys)
}

func (s *Selector) Refresh() error {
	if s.stopping {
		return errors.New("ScreenshotUnavailable")
	}
	if !s.capabilities.Available {
		// A profile can keep its screenshot preferences on a system
		// without a capture backend. There are no shortcuts to bind here.
		return nil
	}
	pref, err := s.preferences()
	if err != nil {
		return err
	}
	if !pref.Enabled {
		s.clear()
	}
	var registrationErrors error
	for full, key := range map[bool]string{false: pref.Region, true: pref.Full} {
		if !pref.Enabled || (!full && !s.capabilities.Region) {
			key = ""
		}
		if s.hotkeys[full] == key {
			continue
		}
		if key != "" {
			if err := platform.RegisterShortcut(key, func() {
				if s.record == nil || !s.record(key) {
					s.TriggerShortcut(full)
				}
			}); err != nil {
				log.Printf("Screenshot shortcut unavailable: %v", err)
				registrationErrors = errors.Join(registrationErrors, err)
				continue
			}
		}
		if old := s.hotkeys[full]; old != "" {
			platform.UnregisterShortcut(old)
		}
		if key == "" {
			delete(s.hotkeys, full)
		} else {
			s.hotkeys[full] = key
		}
	}
	return registrationErrors
}

// TriggerShortcut uses the resident's capture path for both portal bindings and system launchers.
func (s *Selector) TriggerShortcut(full bool) { s.triggerShortcut(full, nil) }

func (s *Selector) triggerShortcut(full bool, authority *screencapture.Authority) {
	if s.stopping || !s.capabilities.Available || (!full && !s.capabilities.Region) {
		if !s.stopping && s.shortcutFailed != nil {
			s.shortcutFailed()
		}
		return
	}
	if request := s.selections.Begin(full, true); request != nil {
		s.start(request, authority, func(err error) {
			if err != nil && !errors.Is(err, context.Canceled) && !s.stopping && s.shortcutFailed != nil {
				s.shortcutFailed()
			}
		})
	}
}

// Capture acknowledges a settings action when its selector is visible or its full frame has been copied.
func (s *Selector) Capture(full bool, authority screencapture.Authority, ready func(error)) {
	if s.stopping || !s.capabilities.Available || (!full && !s.capabilities.Region) {
		ready(errors.New("ScreenshotUnavailable"))
		return
	}
	request := s.selections.Begin(full, false)
	if request == nil {
		ready(errors.New("ScreenshotUnavailable"))
		return
	}
	s.start(request, &authority, ready)
}

func (shot *selection) notify(err error) {
	if shot.ready != nil {
		shot.ready(err)
		shot.ready = nil
	}
}

func (s *Selector) start(request *screencapture.Selection, authority *screencapture.Authority, ready func(error)) {
	if s.diagnostic != nil {
		s.diagnostic("screenshot-start", nil)
	}
	s.ClearFeedback()
	portal := platform.NativeWayland()
	var target captureTarget
	full := request.Full()
	if !portal {
		var ok bool
		target, ok = cursorTarget()
		if !ok {
			s.selections.Cancel()
			if ready != nil {
				ready(errors.New("ScreenTargetUnavailable"))
			}
			return
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 115*time.Second)
	shot := &selection{ctx: ctx, cancel: cancel, request: request, portal: portal, ready: ready, started: time.Now()}
	s.session = shot
	requestPreview := full && s.canPreview && (!portal || platform.SupportsLayerOutput())
	go func() {
		var cursor *protocol.ScreenPoint
		if !portal {
			cursor = &target.point
		}
		capture, err := screencapture.Begin(ctx, s.owner, authority, cursor, portal)
		if err != nil {
			s.end(shot, err)
			return
		}
		frame := capture.Frame()
		if !portal && !target.matches(frame) {
			capture.Close()
			s.end(shot, client.ErrProtocol)
			return
		}
		if full {
			result, err := capture.Deliver(ctx, s.capabilities.SaveToHistory, requestPreview)
			capture.Close()
			mygo.RunOnMain(func() {
				if !s.selections.Current(request) {
					return
				}
				next := s.complete(shot, err, capture.Authority())
				if err != nil || s.stopping {
					return
				}
				if next != nil {
					s.triggerShortcut(false, next)
					return
				}
				if portal {
					if result.PreviewPngBase64 != nil {
						s.showOutputFeedback(result.PreviewPngBase64)
					}
				} else {
					s.showFeedback(target.workArea, result.PreviewPngBase64)
				}
			})
			return
		}
		raw, err := capture.ReadPNG(ctx)
		var bitmap *ui.Bitmap
		if err == nil {
			bitmap, err = ui.DecodeBitmap(raw)
		}
		clear(raw)
		if err != nil {
			capture.Close()
			s.end(shot, err)
			return
		}
		if err := capture.Check(ctx); err != nil {
			capture.Close()
			s.end(shot, err)
			return
		}
		mygo.RunOnMain(func() {
			if ctx.Err() != nil || !s.selections.Present(request) {
				capture.Close()
				if s.selections.Current(shot.request) {
					s.clear()
				}
				return
			}
			shot.capture, shot.bitmap = capture, bitmap
			layer := portal && platform.SupportsLayerOutput()
			if layer && s.regionLayer != nil {
				shot.foreground = true
				s.regionLayer(true)
			}
			s.prepareWindow(layer, shot)
			if layer && !platform.ShowLayerOutput(s.window, true) {
				layerWindow := s.window
				s.window = nil
				layerWindow.Destroy()
				s.prepareWindow(false, shot)
				layer = false
			}
			if !layer {
				if portal {
					s.window.SetFullScreen(true)
				} else if !target.place(s.window, frame) {
					s.clear()
					return
				}
				s.window.Show()
				s.window.Focus()
			}
			s.window.Invalidate()
			shot.notify(nil)
			log.Printf("Screenshot selector ready in %d ms", time.Since(shot.started).Milliseconds())
			go func() { s.end(shot, capture.Watch(ctx, s.owner)) }()
		})
	}()
}

func (s *Selector) draw(shot *selection) {
	captureIsVisible := func() bool {
		return s.selections.Current(shot.request) && shot.bitmap != nil
	}
	imageBounds := func(bounds ui.Rect) ui.Rect {
		if !shot.portal {
			return ui.Rect{W: bounds.W, H: bounds.H}
		}
		frame := shot.capture.Frame()
		return fitScreenshot(bounds.W, bounds.H, frame.Width, frame.Height)
	}
	pane := ui.Box().Style(style.Width(style.Fill), style.Height(style.Fill), style.Cursor(style.CursorCrosshair))
	pane.Draw(func(p *ui.Painter, bounds ui.Rect) {
		if !captureIsVisible() || bounds.W <= 0 || bounds.H <= 0 {
			return
		}
		w, h := bounds.W, bounds.H
		image := imageBounds(bounds)
		p.Image(shot.bitmap, image, ui.FillBox)
		if shot.dragging {
			box := ui.Rect{X: min(shot.start.X, shot.end.X), Y: min(shot.start.Y, shot.end.Y),
				W: max(shot.start.X, shot.end.X) - min(shot.start.X, shot.end.X), H: max(shot.start.Y, shot.end.Y) - min(shot.start.Y, shot.end.Y)}
			shade := style.RGBA(0, 0, 0, .28)
			p.Fill(ui.Rect{W: w, H: box.Y}, shade, 0)
			p.Fill(ui.Rect{Y: box.Y + box.H, W: w, H: h - box.Y - box.H}, shade, 0)
			p.Fill(ui.Rect{Y: box.Y, W: box.X, H: box.H}, shade, 0)
			p.Fill(ui.Rect{X: box.X + box.W, Y: box.Y, W: w - box.X - box.W, H: box.H}, shade, 0)
			p.Border(box, style.Hex("#ffffff"), 1, 0)
			phase := float32(time.Since(shot.started).Milliseconds()%800) / 100
			dash := style.Hex("#202124")
			for x := -phase; x < box.W; x += 8 {
				if x+4 <= 0 {
					continue
				}
				p.Line(box.X+max(0, x), box.Y, box.X+min(box.W, x+4), box.Y, 1, dash)
				p.Line(box.X+max(0, x), box.Y+box.H, box.X+min(box.W, x+4), box.Y+box.H, 1, dash)
			}
			for y := -phase; y < box.H; y += 8 {
				if y+4 <= 0 {
					continue
				}
				p.Line(box.X, box.Y+max(0, y), box.X, box.Y+min(box.H, y+4), 1, dash)
				p.Line(box.X+box.W, box.Y+max(0, y), box.X+box.W, box.Y+min(box.H, y+4), 1, dash)
			}
			p.RepaintNext()
		}
	})
	ui.Shortcut(0, ui.KeyEscape, func() {
		if s.selections.Current(shot.request) {
			s.clear()
		}
	})
	pane.OnPointer(func(ev ui.PointerEvent) {
		if !captureIsVisible() {
			return
		}
		if ev.Kind == ui.PointerCancel {
			shot.dragging = false
			pane.Repaint()
			return
		}
		if ev.Button != 0 {
			return
		}
		image := imageBounds(pane.Bounds())
		if image.W <= 0 || image.H <= 0 {
			return
		}
		pos := ui.Point{X: min(image.X+image.W, max(image.X, ev.X)), Y: min(image.Y+image.H, max(image.Y, ev.Y))}
		switch ev.Kind {
		case ui.PointerPress:
			if ev.X != pos.X || ev.Y != pos.Y {
				return
			}
			shot.start, shot.end, shot.dragging = pos, pos, true
		case ui.PointerMove:
			if !shot.dragging {
				return
			}
			shot.end = pos
		case ui.PointerRelease:
			if !shot.dragging {
				return
			}
			shot.end, shot.dragging = pos, false
			s.crop(shot, image)
		}
		pane.Repaint()
	})
}

func fitScreenshot(width, height float32, pixelsWide, pixelsHigh uint32) ui.Rect {
	if pixelsWide == 0 || pixelsHigh == 0 {
		return ui.Rect{}
	}
	scale := min(width/float32(pixelsWide), height/float32(pixelsHigh))
	w, h := scale*float32(pixelsWide), scale*float32(pixelsHigh)
	return ui.Rect{X: (width - w) / 2, Y: (height - h) / 2, W: w, H: h}
}

func (s *Selector) crop(shot *selection, image ui.Rect) {
	frame := shot.capture.Frame()
	px := func(point, origin, span float32, size uint32) int64 {
		return int64(math.Round(float64(point-origin) / float64(span) * float64(size)))
	}
	x1 := px(min(shot.start.X, shot.end.X), image.X, image.W, frame.Width)
	x2 := px(max(shot.start.X, shot.end.X), image.X, image.W, frame.Width)
	y1 := px(min(shot.start.Y, shot.end.Y), image.Y, image.H, frame.Height)
	y2 := px(max(shot.start.Y, shot.end.Y), image.Y, image.H, frame.Height)
	log.Printf("Screenshot selection: %dx%d pixels, viewport %.0fx%.0f", x2-x1, y2-y1, image.W, image.H)
	if x1 == x2 || y1 == y2 || !s.selections.Submit(shot.request) {
		return
	}
	capture := shot.capture
	shot.bitmap = nil
	s.window.Hide()
	go func() {
		ctx, cancel := context.WithTimeout(shot.ctx, 10*time.Second)
		defer cancel()
		err := capture.CropAndDeliver(ctx, frame.X+x1, frame.Y+y1, uint32(x2-x1), uint32(y2-y1), s.capabilities.SaveToHistory)
		s.end(shot, err)
	}()
}

func (s *Selector) end(shot *selection, err error) {
	mygo.RunOnMain(func() {
		s.complete(shot, err, screencapture.Authority{})
	})
}

func (s *Selector) complete(shot *selection, err error, authority screencapture.Authority) *screencapture.Authority {
	accepted, next := s.selections.Finish(shot.request, err == nil, authority)
	if !accepted {
		return nil
	}
	if s.diagnostic != nil {
		s.diagnostic("screenshot-ended", err)
	}
	if err != nil {
		log.Printf("Screenshot ended: %v", err)
	}
	shot.notify(err)
	s.releaseSelection()
	return next
}

func (s *Selector) clear() {
	s.selections.Cancel()
	s.releaseSelection()
}

func (s *Selector) releaseSelection() {
	shot := s.session
	if shot == nil {
		return
	}
	s.session = nil
	if s.diagnostic != nil {
		s.diagnostic("screenshot-cleared", nil)
	}
	shot.notify(context.Canceled)
	shot.cancel()
	if shot.capture != nil {
		shot.capture.Close()
	}
	shot.bitmap = nil
	if window := s.window; window != nil {
		s.window = nil
		if !s.stopping {
			window.Destroy()
			go debug.FreeOSMemory()
		}
	}
	if shot.foreground && s.regionLayer != nil {
		s.regionLayer(false)
	}
}
