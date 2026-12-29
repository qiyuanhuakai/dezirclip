package windowappearance

import (
	"fmt"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Feed a restrained tint to AppKit itself. Painting a second panel on top
// obscures the system material, especially for high opacity preferences.
func TintGlass(w *mygo.Window, color style.Color, percent int) {
	if w == nil || w.IsDestroyed() {
		return
	}
	alpha := max(0, min(100, percent)) * 64 / 100
	_ = w.SetVibrancyTint(fmt.Sprintf("#%02x%02x%02x%02x", color.R, color.G, color.B, alpha))
}

// GlassRim lights opposite shoulders of the window. The compositor retains
// the live desktop pixels; no readback or screen capture is involved.
func GlassRim(c *ui.Context, mode string) style.Attr {
	peak, trough := style.Hex("#ffffffdb"), style.Hex("#29385730")
	if mode == "dark" {
		peak, trough = style.Hex("#ffffff73"), style.Hex("#05082299")
	}
	rim := ui.BorderGradient(ui.ConicGradient{Angle: -42, Stops: []ui.GradientStop{
		{At: 0, Color: peak}, {At: .22, Color: trough}, {At: .5, Color: peak.Alpha(.66)}, {At: .78, Color: trough}, {At: 1, Color: peak},
	}})
	return style.Dynamic(func() style.Attr {
		if prefs := c.Preferences(); prefs.HighContrast || prefs.ReduceTransparency {
			return style.Attr{}
		}
		return rim
	})
}
