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

func Apply(w *mygo.Window, frame Frame, mode string, _ bool) error {
	theme := frame.Kind
	if err := w.SetBackgroundColor("#00000000"); err != nil {
		return err
	}
	material := mygo.VibrancyNone
	switch theme {
	case "liquid-glass":
		material = mygo.VibrancyGlass
		if SystemGlass(theme) {
			material = mygo.VibrancyGlassClear
		}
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
