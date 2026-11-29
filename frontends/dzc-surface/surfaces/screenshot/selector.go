package screenshot

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"math"
	"runtime/debug"
	"slices"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/dezirclip/clients/go/client"
	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/internal/desktop/platform"
)

type Selector struct {
	diagnostic    func(string, error)
	record        func(string) bool
	window        *mygo.Window
	feedback      *mygo.Window
	stopping      bool
	supported     bool
	saveToHistory bool
	canPreview    bool
	canCrop       bool
	owner         *client.Client
	session       *selection
	pendingRegion bool
	hotkeys       map[bool]string
}

// A selection owns one private IPC connection and one frozen monitor image.
type selection struct {
	ready      func(error)
	full       bool
	portal     bool
	host       *client.Client
	state      protocol.RuntimeState
	frame      protocol.ScreenImage
	bitmap     *ui.Bitmap
	cancel     context.CancelFunc
	start, end ui.Point
	dragging   bool
	started    time.Time
}

func (s *Selector) SetShortcutRecorder(record func(string) bool) { s.record = record }

func (s *Selector) SetDiagnostic(record func(string, error)) { s.diagnostic = record }

func (s *Selector) HasShortcut() bool { return len(s.hotkeys) != 0 }

func New(owner *client.Client) *Selector {
	s := &Selector{owner: owner, hotkeys: make(map[bool]string)}
	var caps protocol.CapabilityReport
	if err := owner.DesktopCall(context.Background(), protocol.MethodCapabilities, protocol.EmptyParams{}, "CapabilityReport", &caps); err != nil {
		return s
	}
	if !slices.Contains(caps.Methods, string(protocol.MethodDesktopScreenFinish)) {
		if !slices.Contains(caps.Methods, string(protocol.MethodDesktopScreenSave)) {
			return s
		}
		s.saveToHistory = true
	}
	if !slices.Contains(caps.Methods, string(protocol.MethodDesktopScreenBegin)) {
		return s
	}
	s.supported = true
	s.canCrop = slices.Contains(caps.Methods, "desktop.screen.crop")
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

func (s *Selector) prepareWindow() {
	s.window = mygo.NewWindow(mygo.WindowOptions{Title: "DezirClip 截图", Hidden: true, Frameless: true, Width: 1, Height: 1,
		Content: ui.View(func(c *ui.Context) {
			if s.session != nil {
				s.draw(c, s.session)
			}
		})})
	s.window.OnClose(func(e *mygo.CloseEvent) {
		if !s.stopping {
			e.PreventDefault()
			s.clear()
		}
	})
	s.window.SetAlwaysOnTop(true)
}

func (s *Selector) preferences() (protocol.ScreenPreferences, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	host, err := s.owner.DesktopConnection(ctx)
	if err != nil {
		return protocol.ScreenPreferences{}, err
	}
	defer host.Close()
	return screenPreferences(ctx, host)
}

func screenPreferences(ctx context.Context, host *client.Client) (protocol.ScreenPreferences, error) {
	var pref protocol.ScreenPreferences
	err := host.Call(ctx, protocol.MethodDesktopScreenPreferences, protocol.EmptyParams{}, "ScreenPreferences", &pref)
	return pref, err
}

func (s *Selector) ClearShortcuts() {
	for _, key := range s.hotkeys {
		mygo.GlobalShortcut.Unregister(key)
	}
	clear(s.hotkeys)
}

func (s *Selector) Refresh() error {
	if s.stopping {
		return errors.New("ScreenshotUnavailable")
	}
	if !s.supported {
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
		if !pref.Enabled || (!full && !s.canCrop) {
			key = ""
		}
		if s.hotkeys[full] == key {
			continue
		}
		if key != "" {
			if err := mygo.GlobalShortcut.Register(key, func() {
				if s.record == nil || !s.record(key) {
					s.begin(full)
				}
			}); err != nil {
				log.Printf("Screenshot shortcut unavailable: %v", err)
				registrationErrors = errors.Join(registrationErrors, err)
				continue
			}
		}
		if old := s.hotkeys[full]; old != "" {
			mygo.GlobalShortcut.Unregister(old)
		}
		if key == "" {
			delete(s.hotkeys, full)
		} else {
			s.hotkeys[full] = key
		}
	}
	return registrationErrors
}

func (s *Selector) begin(full bool) {
	if s.session != nil {
		if s.session.full && !full {
			s.pendingRegion = true
		}
		return
	}
	s.start(full, nil, nil)
}

// Capture acknowledges a settings action when its selector is visible or its full frame has been copied.
func (s *Selector) Capture(full bool, epoch uint64, ready func(error)) {
	if !s.supported || s.stopping || s.session != nil {
		ready(errors.New("ScreenshotUnavailable"))
		return
	}
	s.start(full, &epoch, ready)
}

func (shot *selection) notify(err error) {
	if shot.ready != nil {
		shot.ready(err)
		shot.ready = nil
	}
}

func (s *Selector) start(full bool, epoch *uint64, ready func(error)) {
	if s.diagnostic != nil {
		s.diagnostic("screenshot-start", nil)
	}
	s.ClearFeedback()
	portal := platform.NativeWayland()
	var target captureTarget
	if !full && !s.canCrop {
		if ready != nil {
			ready(errors.New("ScreenshotUnavailable"))
		}
		return
	}
	if !portal {
		var ok bool
		target, ok = cursorTarget()
		if !ok {
			if ready != nil {
				ready(errors.New("ScreenTargetUnavailable"))
			}
			return
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 115*time.Second)
	shot := &selection{cancel: cancel, full: full, portal: portal, ready: ready, started: time.Now()}
	s.session = shot
	requestPreview := full && s.canPreview && (!portal || platform.SupportsLayerOutput())
	go func() {
		var host *client.Client
		var state protocol.RuntimeState
		var frame protocol.ScreenImage
		err := retryBusyBegin(ctx, func() (attemptErr error) {
			preflight, cancelPreflight := context.WithTimeout(ctx, 2*time.Second)
			defer cancelPreflight()
			host, attemptErr = s.owner.DesktopConnection(preflight)
			if attemptErr != nil {
				return attemptErr
			}
			defer func() {
				if attemptErr != nil {
					host.Close()
				}
			}()
			state = host.Hello().State
			if epoch != nil && state.PrivacyEpoch != *epoch {
				return errors.New("PrivacyEpochChanged")
			}
			pref, err := screenPreferences(preflight, host)
			if err != nil {
				return err
			}
			if !pref.Enabled {
				return errors.New("ScreenshotUnavailable")
			}
			cancelPreflight()
			request := protocol.ScreenBeginParams{ServiceInstanceId: state.ServiceInstanceId, ExpectedEpoch: state.PrivacyEpoch}
			if portal {
				request.Portal = &portal
			} else {
				request.Cursor = &target.point
			}
			return host.Call(ctx, protocol.MethodDesktopScreenBegin, request, "ScreenImage", &frame)
		})
		if err != nil {
			s.end(shot, err)
			return
		}
		if !portal && !target.matches(frame) {
			host.Close()
			s.end(shot, client.ErrProtocol)
			return
		}
		if full {
			result, err := s.finish(ctx, host, state, frame, requestPreview)
			host.Close()
			mygo.RunOnMain(func() {
				if s.session != shot {
					return
				}
				if err == nil && !s.stopping && !s.pendingRegion {
					if portal {
						if result.PreviewPngBase64 != nil {
							s.showOutputFeedback(result.PreviewPngBase64)
						}
					} else {
						s.showFeedback(target.workArea, result.PreviewPngBase64)
					}
				}
				s.complete(shot, err)
			})
			return
		}
		raw, err := host.ReadScreenPNG(ctx, state, frame)
		var bitmap *ui.Bitmap
		if err == nil {
			bitmap, err = ui.DecodeBitmap(raw)
		}
		clear(raw)
		if err != nil {
			host.Close()
			s.end(shot, err)
			return
		}
		var current protocol.RuntimeState
		err = host.Call(ctx, protocol.MethodHealth, protocol.EmptyParams{}, "RuntimeState", &current)
		if err != nil || current.PrivacyEpoch != state.PrivacyEpoch || current.ServiceInstanceId != state.ServiceInstanceId {
			host.Close()
			s.end(shot, client.ErrProtocol)
			return
		}
		mygo.RunOnMain(func() {
			if s.session != shot || ctx.Err() != nil {
				host.Close()
				if s.session == shot {
					s.clear()
				}
				return
			}
			shot.host, shot.state, shot.frame, shot.bitmap = host, state, frame, bitmap
			s.prepareWindow()
			if portal {
				// The compositor chooses the output. Pixels are addressed relative
				// to the approved image, regardless of the output's size.
				s.window.SetFullScreen(true)
			} else if !target.place(s.window, frame) {
				s.clear()
				return
			}
			s.window.Show()
			s.window.Focus()
			s.window.Invalidate()
			shot.notify(nil)
			log.Printf("Screenshot selector ready in %d ms", time.Since(shot.started).Milliseconds())
			go s.watch(ctx, shot, state)
		})
	}()
}

func (s *Selector) watch(ctx context.Context, shot *selection, state protocol.RuntimeState) {
	events, err := s.owner.DesktopConnection(ctx)
	if err == nil {
		defer events.Close()
		cursor := state.EventSequence
		for ctx.Err() == nil {
			var update protocol.EventsResult
			wait := uint16(1000)
			err = events.Call(ctx, protocol.MethodEventsSubscribe, protocol.SubscribeParams{AfterSequence: cursor, WaitMs: &wait}, "EventsResult", &update)
			if err != nil || update.State.PrivacyEpoch != state.PrivacyEpoch || update.State.ServiceInstanceId != state.ServiceInstanceId {
				break
			}
			cursor = update.State.EventSequence
		}
	}
	s.end(shot, err)
}

func (s *Selector) draw(c *ui.Context, shot *selection) {
	if s.session != shot || shot.bitmap == nil {
		return
	}
	w, h := c.Size()
	if w <= 0 || h <= 0 {
		return
	}
	image := ui.Rect{W: w, H: h}
	if shot.portal {
		image = fitScreenshot(w, h, shot.frame.Width, shot.frame.Height)
	}
	pane := ui.Column(c).Fill().Cursor(ui.CursorCrosshair)
	pane.Draw(func(p *ui.Painter, _ ui.Rect) {
		p.Image(shot.bitmap, image, ui.FillBox)
		if shot.dragging {
			box := ui.Rect{X: min(shot.start.X, shot.end.X), Y: min(shot.start.Y, shot.end.Y),
				W: max(shot.start.X, shot.end.X) - min(shot.start.X, shot.end.X), H: max(shot.start.Y, shot.end.Y) - min(shot.start.Y, shot.end.Y)}
			shade := ui.RGBA(0, 0, 0, .28)
			p.Fill(ui.Rect{W: w, H: box.Y}, shade, 0)
			p.Fill(ui.Rect{Y: box.Y + box.H, W: w, H: h - box.Y - box.H}, shade, 0)
			p.Fill(ui.Rect{Y: box.Y, W: box.X, H: box.H}, shade, 0)
			p.Fill(ui.Rect{X: box.X + box.W, Y: box.Y, W: w - box.X - box.W, H: box.H}, shade, 0)
			p.Stroke(box, ui.Hex("#ffffff"), 0, 1)
			phase := float32(time.Since(shot.started).Milliseconds()%800) / 100
			for x := -phase; x < box.W; x += 8 {
				if x+4 <= 0 {
					continue
				}
				p.Line(box.X+max(0, x), box.Y, box.X+min(box.W, x+4), box.Y, 1, ui.Hex("#202124"))
				p.Line(box.X+max(0, x), box.Y+box.H, box.X+min(box.W, x+4), box.Y+box.H, 1, ui.Hex("#202124"))
			}
			for y := -phase; y < box.H; y += 8 {
				if y+4 <= 0 {
					continue
				}
				p.Line(box.X, box.Y+max(0, y), box.X, box.Y+min(box.H, y+4), 1, ui.Hex("#202124"))
				p.Line(box.X+box.W, box.Y+max(0, y), box.X+box.W, box.Y+min(box.H, y+4), 1, ui.Hex("#202124"))
			}
			p.AnimationFrame()
		}
	})
	c.OnShortcut(0, ui.KeyEscape, s.clear)
	pane.HandleInput(func(ev ui.InputEvent) bool {
		if s.session != shot || shot.bitmap == nil {
			return false
		}
		pos := ui.Point{X: min(image.X+image.W, max(image.X, ev.X)), Y: min(image.Y+image.H, max(image.Y, ev.Y))}
		switch ev.Kind {
		case ui.InputPointerDown:
			if ev.Button != 0 || ev.X != pos.X || ev.Y != pos.Y {
				return false
			}
			shot.start, shot.end, shot.dragging = pos, pos, true
		case ui.InputPointerMove:
			if !shot.dragging {
				return false
			}
			shot.end = pos
		case ui.InputPointerUp:
			if ev.Button != 0 || !shot.dragging {
				return false
			}
			shot.end, shot.dragging = pos, false
			s.crop(shot, image)
		default:
			return false
		}
		return true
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
	frame := shot.frame
	px := func(point, origin, span float32, size uint32) int64 {
		return int64(math.Round(float64(point-origin) / float64(span) * float64(size)))
	}
	x1 := px(min(shot.start.X, shot.end.X), image.X, image.W, frame.Width)
	x2 := px(max(shot.start.X, shot.end.X), image.X, image.W, frame.Width)
	y1 := px(min(shot.start.Y, shot.end.Y), image.Y, image.H, frame.Height)
	y2 := px(max(shot.start.Y, shot.end.Y), image.Y, image.H, frame.Height)
	log.Printf("Screenshot selection: %dx%d pixels, viewport %.0fx%.0f", x2-x1, y2-y1, image.W, image.H)
	if x1 == x2 || y1 == y2 {
		return
	}
	host, state := shot.host, shot.state
	shot.bitmap = nil
	s.window.Hide()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		params := protocol.ScreenCropParams{ServiceInstanceId: state.ServiceInstanceId, ExpectedEpoch: state.PrivacyEpoch,
			Token: frame.Token, X: frame.X + x1, Y: frame.Y + y1, Width: uint32(x2 - x1), Height: uint32(y2 - y1)}
		var cropped protocol.ScreenImage
		err := host.Call(ctx, protocol.MethodDesktopScreenCrop, params, "ScreenImage", &cropped)
		if err == nil {
			_, err = s.finish(ctx, host, state, cropped, false)
		}
		s.end(shot, err)
	}()
}

func (s *Selector) finish(ctx context.Context, host *client.Client, state protocol.RuntimeState, frame protocol.ScreenImage, preview bool) (protocol.ScreenFinishResult, error) {
	request := protocol.ScreenSessionParams{ServiceInstanceId: state.ServiceInstanceId, ExpectedEpoch: state.PrivacyEpoch, Token: frame.Token}
	if s.saveToHistory {
		var saved protocol.OperationResult
		err := host.Call(ctx, protocol.MethodDesktopScreenSave, request, "OperationResult", &saved)
		if err == nil && !saved.Performed {
			err = errors.New("ScreenshotHistoryNotSaved")
		}
		return protocol.ScreenFinishResult{}, err
	}
	if preview {
		request.Preview = &preview
	}
	var result protocol.ScreenFinishResult
	err := host.Call(ctx, protocol.MethodDesktopScreenFinish, request, "ScreenFinishResult", &result)
	if err == nil && !result.Copied {
		return result, client.ErrProtocol
	}
	return result, err
}

func (s *Selector) end(shot *selection, err error) {
	mygo.RunOnMain(func() {
		if s.session == shot {
			s.complete(shot, err)
		}
	})
}

func (s *Selector) complete(shot *selection, err error) {
	if s.diagnostic != nil {
		s.diagnostic("screenshot-ended", err)
	}
	if err != nil {
		log.Printf("Screenshot ended: %v", err)
	}
	shot.notify(err)
	next := s.pendingRegion && err == nil && !s.stopping
	s.clear()
	if next {
		s.begin(false)
	}
}

func (s *Selector) clear() {
	s.pendingRegion = false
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
	if shot.host != nil {
		shot.host.Close()
	}
	shot.bitmap = nil
	if window := s.window; window != nil {
		s.window = nil
		if !s.stopping {
			window.Destroy()
			go debug.FreeOSMemory()
		}
	}
}
