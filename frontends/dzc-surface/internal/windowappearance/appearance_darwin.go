package windowappearance

import (
	"github.com/ebitengine/purego/objc"
	"github.com/egoist/mygo"
)

func SystemGlass(theme string) bool {
	return theme == "liquid-glass" && objc.GetClass("NSGlassEffectView") != 0
}

// Available reports whether this shell has a native compositor implementation.
func Available(theme string) bool {
	return theme == "mica" || theme == "acrylic" || theme == "liquid-glass" || theme == "macos" || theme == "scifi"
}

// On AppKit a clear tint still leaves the effect view blurring the desktop.
// Only add/remove that view when crossing zero, never on every drag sample.
// Access is confined to the UI thread.
type glassState struct{ active, enabled bool }

var glassWindows = make(map[*mygo.Window]glassState)

func glassMaterial(enabled bool) mygo.Vibrancy {
	if !enabled {
		return mygo.VibrancyNone
	}
	if SystemGlass(LiquidGlass) {
		return mygo.VibrancyGlassClear
	}
	return mygo.VibrancyGlass
}

func updateGlass(w *mygo.Window, percent int) {
	mygo.RunOnMain(func() {
		enabled := percent > 0
		if old := glassWindows[w]; old.active && old.enabled != enabled && !w.IsDestroyed() {
			glassWindows[w] = glassState{active: true, enabled: enabled}
			w.SetVibrancy(glassMaterial(enabled))
		}
	})
}

func Apply(w *mygo.Window, frame Frame, mode string, _ bool) error {
	theme := frame.Kind
	if err := w.SetBackgroundColor("#00000000"); err != nil {
		return err
	}
	material := mygo.VibrancyNone
	switch theme {
	case LiquidGlass:
		material = glassMaterial(frame.glassTransparency < 100)
	case "acrylic", "scifi":
		material = mygo.VibrancyHUD
	case "mica":
		material = mygo.VibrancyUnderWindow
	case "macos":
		material = mygo.VibrancyPopover
	}
	mygo.RunOnMain(func() {
		if w.IsDestroyed() {
			return
		}
		name := "NSAppearanceNameAqua"
		if mode == "dark" {
			name = "NSAppearanceNameDarkAqua"
		}
		str := objc.ID(objc.GetClass("NSString")).Send(objc.RegisterName("stringWithUTF8String:"), name)
		look := objc.ID(objc.GetClass("NSAppearance")).Send(objc.RegisterName("appearanceNamed:"), str)
		objc.ID(w.NativeHandle()).Send(objc.RegisterName("setAppearance:"), look)
		if _, tracked := glassWindows[w]; tracked || theme == LiquidGlass {
			if !tracked {
				w.OnClosed(func() { delete(glassWindows, w) })
			}
			glassWindows[w] = glassState{active: theme == LiquidGlass, enabled: material != mygo.VibrancyNone}
		}
		w.SetVibrancy(material)
		// A passive panel is intentionally not key. Keep AppKit from frosting
		// the clear glass as inactive, without taking keyboard focus.
		w.SetActiveAppearance(SystemGlass(theme))
		if !SystemGlass(theme) {
			_ = w.SetVibrancyTint("")
		}
	})
	return nil
}

func SetCustomFrame(w *mygo.Window, custom bool) error {
	// A window-wide effect would fill the transparent gaps between sectors.
	if custom {
		w.SetVibrancy(mygo.VibrancyNone)
	}
	w.SetHasShadow(!custom)
	return nil
}
