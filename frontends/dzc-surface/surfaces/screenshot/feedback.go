package screenshot

import (
	"github.com/MoeForge/moego/base64"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/internal/desktop/platform"
)

const (
	feedbackWidth    = 206
	feedbackHeight   = 132
	feedbackTravel   = 340 * time.Millisecond
	feedbackLifetime = 980 * time.Millisecond
)

// ClearFeedback removes the transient preview before another capture or privacy transition.
func (s *Selector) ClearFeedback() {
	if window := s.feedback; window != nil {
		s.feedback = nil
		window.Destroy()
	}
}

func (s *Selector) showFeedback(area mygo.Rectangle, encoded *string) {
	if area.Width < 240 || area.Height < 180 {
		return
	}
	preview := decodeFeedback(encoded)
	s.ClearFeedback()
	const width, height = feedbackWidth, feedbackHeight
	window := mygo.NewWindow(mygo.WindowOptions{
		Title: "DezirClip", Width: width, Height: height,
		Hidden: true, Panel: true, Frameless: true, Transparent: true, DisableShadow: true,
		SkipTaskbar: true, DisableResize: true,
		Content: ui.View(func() {
			ui.Box().Style(
				style.Width(style.Fill), style.Height(style.Fill), style.Radius(12), style.Padding(4),
				style.Background(style.Hex("#202632")), style.Align(style.Center), style.Justify(style.Center),
			).Children(func() {
				if preview != nil {
					ui.Box().Style(style.Width(style.Fill), style.Height(style.Fill)).Draw(func(p *ui.Painter, r ui.Rect) {
						p.Image(preview, r, ui.Contain)
					})
				} else {
					ui.Text("✓").Style(style.TextColor(style.Hex("#63f59d")), style.FontSize(44))
				}
			})
		}),
	})
	s.feedback = window
	window.SetIgnoreMouseEvents(true)
	window.SetAlwaysOnTop(true)
	right, bottom := area.X+area.Width-20, area.Y+area.Height-20
	startX, startY := area.X+(area.Width-width)/2, area.Y+(area.Height-height)/2
	window.SetContentBounds(mygo.Rectangle{X: startX, Y: startY, Width: width, Height: height})
	window.ShowInactive()
	s.animateFeedback(window, func(progress float64) {
		w, h := width-int(48*progress), height-int(30*progress)
		window.SetContentBounds(mygo.Rectangle{
			X:     startX + int(float64(right-w-startX)*progress),
			Y:     startY + int(float64(bottom-h-startY)*progress),
			Width: w, Height: h,
		})
	})
}

func (s *Selector) showOutputFeedback(encoded *string) {
	preview := decodeFeedback(encoded)
	if preview == nil {
		return
	}
	s.ClearFeedback()
	progress := float64(0)
	theme := ui.LightTheme()
	theme.Background = style.Transparent
	var pane ui.Element
	window := mygo.NewWindow(mygo.WindowOptions{
		Title: "DezirClip", Width: 1, Height: 1,
		Hidden: true, Frameless: true, Transparent: true, DisableShadow: true,
		SkipTaskbar: true, AlwaysOnTop: true,
		Content: ui.View(func() {
			c := ui.Current()
			c.SetTheme(theme)
			pane = ui.Box().Style(style.Width(style.Fill), style.Height(style.Fill)).Draw(func(p *ui.Painter, surface ui.Rect) {
				amount := progress
				if c.Preferences().ReduceMotion {
					amount = 1
				}
				w, h := feedbackWidth-48*amount, feedbackHeight-30*amount
				x, y := (float64(surface.W)-w)/2, (float64(surface.H)-h)/2
				x += (float64(surface.W) - 20 - w - x) * amount
				y += (float64(surface.H) - 20 - h - y) * amount
				rect := ui.Rect{X: surface.X + float32(x), Y: surface.Y + float32(y), W: float32(w), H: float32(h)}
				p.Fill(rect, style.Hex("#202632"), 12)
				p.Image(preview, ui.Rect{X: rect.X + 4, Y: rect.Y + 4, W: rect.W - 8, H: rect.H - 8}, ui.Contain)
			})
		}),
	})
	if !platform.ShowLayerOutput(window, false) {
		window.Destroy()
		return
	}
	s.feedback = window
	s.animateFeedback(window, func(amount float64) {
		progress = amount
		pane.Repaint()
	})
}

func decodeFeedback(encoded *string) *ui.Bitmap {
	if encoded == nil {
		return nil
	}
	bytes, err := base64.StdEncoding.DecodeString(*encoded)
	defer clear(bytes)
	if err != nil {
		return nil
	}
	preview, _ := ui.DecodeBitmap(bytes)
	return preview
}

func (s *Selector) animateFeedback(window *mygo.Window, draw func(float64)) {
	started := time.Now()
	var advance func()
	advance = func() {
		if s.feedback != window || s.stopping {
			return
		}
		elapsed := time.Since(started)
		if elapsed >= feedbackLifetime {
			s.ClearFeedback()
			return
		}
		remaining := 1 - min(1, float64(elapsed)/float64(feedbackTravel))
		draw(1 - remaining*remaining*remaining)
		if elapsed >= feedbackTravel {
			time.AfterFunc(feedbackLifetime-elapsed, func() { mygo.RunOnMain(advance) })
		} else {
			time.AfterFunc(16*time.Millisecond, func() { mygo.RunOnMain(advance) })
		}
	}
	advance()
}
