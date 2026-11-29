package screenshot

import (
	"encoding/base64"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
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
	var preview *ui.Bitmap
	if encoded != nil {
		bytes, err := base64.StdEncoding.DecodeString(*encoded)
		if err == nil {
			preview, _ = ui.DecodeBitmap(bytes)
		}
		clear(bytes)
	}
	s.ClearFeedback()
	const width, height = 206, 132
	window := mygo.NewWindow(mygo.WindowOptions{
		Title: "DezirClip", Width: width, Height: height,
		Hidden: true, Panel: true, Frameless: true, Transparent: true, DisableShadow: true,
		SkipTaskbar: true, DisableResize: true,
		Content: ui.View(func(c *ui.Context) {
			ui.Box(c).Fill().Radius(12).Padding(4).Background(ui.Hex("#202632")).Center().Children(func() {
				if preview != nil {
					ui.Box(c).Fill().Draw(func(p *ui.Painter, r ui.Rect) {
						p.Image(preview, r, ui.Contain)
					})
				} else {
					ui.Text(c, "✓").TextColor(ui.Hex("#63f59d")).FontSize(44)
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
	const travel = 340 * time.Millisecond
	const lifetime = 980 * time.Millisecond
	started := time.Now()
	var advance func()
	advance = func() {
		if s.feedback != window || s.stopping {
			return
		}
		elapsed := time.Since(started)
		if elapsed >= lifetime {
			s.ClearFeedback()
			return
		}
		remaining := 1 - min(1, float64(elapsed)/float64(travel))
		progress := 1 - remaining*remaining*remaining
		w, h := width-int(48*progress), height-int(30*progress)
		window.SetContentBounds(mygo.Rectangle{
			X:     startX + int(float64(right-w-startX)*progress),
			Y:     startY + int(float64(bottom-h-startY)*progress),
			Width: w, Height: h,
		})
		if elapsed >= travel {
			time.AfterFunc(lifetime-elapsed, func() { mygo.RunOnMain(advance) })
		} else {
			time.AfterFunc(16*time.Millisecond, func() { mygo.RunOnMain(advance) })
		}
	}
	advance()
}
