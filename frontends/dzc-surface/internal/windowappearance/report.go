package windowappearance

import (
	"log"
	"runtime"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/desktop"
)

// Contour keeps the recipe for diagnostics and disables rectangular effects.
func (f Frame) Contour() Frame { return Frame{Kind: "contour", skin: f.skin} }

// Report describes this surface only. An image in the main window is never
// a source for the clipboard preview or the quick-paste overlay.
func (f Frame) Report(w *mygo.Window, mode string, prefs ui.Preferences, image bool) desktop.MaterialReport {
	if f.skin == nil {
		return desktop.MaterialReport{}
	}
	system := w != nil && Active(w, f.Kind)
	env := desktop.Environment{ReduceTransparency: prefs.ReduceTransparency, HighContrast: prefs.HighContrast}
	tint := f.skin.UsesWindowTint(mode)
	if f.Kind != "contour" {
		env.Tint = tint
		env.Image = image
		env.Blur = system && f.Kind == Blur
		env.Mica = system && f.Kind == "mica" && runtime.GOOS == "windows"
		env.Acrylic = system && f.Kind == "acrylic" && runtime.GOOS == "windows"
		env.LiquidGlass = system && SystemGlass(f.Kind)
		if image && (!tint || f.Kind == LiquidGlass) {
			window, _ := f.skin.Window(mode, true)
			k, _ := f.skin.Kit(mode)
			strength, _ := k.DesktopBlur()
			env.ImageBlur = window.BackdropBlur > 0 && strength > 0 || f.Kind == LiquidGlass && window.Gradient == nil
			env.Tint = true
		}
	}
	result, err := f.skin.ResolveMaterial(mode, env)
	if err != nil {
		return desktop.MaterialReport{Requested: f.skin.Material(), Effective: "opaque", Status: "rejected", Reason: "invalid-mode"}
	}
	if prefs.HighContrast {
		v := uint8(255)
		if mode == "dark" {
			v = 0
		}
		result.Fallback = [4]uint8{v, v, v, 255}
	}
	if result.Requested == "opaque" || prefs.ReduceTransparency || prefs.HighContrast {
		return result
	}
	if f.Kind == LiquidGlass && f.glassTransparency == 100 {
		result.Effective, result.Status, result.Reason = "transparent", "disabled", "zero-opacity"
		return result
	}
	if f.Kind == LiquidGlass && !image && system && runtime.GOOS == "windows" {
		result.Effective, result.Status, result.Reason = "host-glass", "approximate", "compositor"
	}
	if f.Kind == "contour" {
		result.Reason = "window-shape"
	}
	if runtime.GOOS == "darwin" && !image && system && !env.LiquidGlass {
		result.Effective, result.Status, result.Reason = "vibrancy", "approximate", "appkit-material"
	}
	return result
}

// Observe only changes to material inputs. Slider motion, resizes and time
// samples don't need to resolve the skin or query the compositor again.
func (f Frame) Observe(c *ui.Context, w *mygo.Window, mode, role string, opacity func() int, hasImage func() bool) *ui.Memo[desktop.MaterialReport] {
	image := ui.NewMemo(func() bool { return hasImage != nil && hasImage() })
	clear := ui.NewMemo(func() bool { return f.Kind == LiquidGlass && opacity() == 0 })
	if f.Kind == LiquidGlass && w != nil {
		ui.Effect(func() { f.UpdateGlass(w, opacity()) })
	}
	state := ui.NewMemo(func() desktop.MaterialReport {
		frame := f.WithGlassOpacity(100)
		if clear.Get() {
			frame = f.WithGlassOpacity(0)
		}
		return frame.Report(w, mode, c.Preferences(), image.Get())
	})
	if w != nil && f.skin != nil {
		ui.Effect(func() {
			r := state.Get()
			log.Printf("material window=%s requested=%s effective=%s status=%s reason=%s opaque=%v", role, r.Requested, r.Effective, r.Status, r.Reason, r.Fallback)
		})
	}
	return state
}
