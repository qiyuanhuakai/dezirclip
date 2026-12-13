package windowappearance

import (
	"fmt"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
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
