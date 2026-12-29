package windowappearance

import (
	"unsafe"

	"github.com/egoist/mygo"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/internal/model"
	"golang.org/x/sys/windows"
)

var setComposition = windows.NewLazySystemDLL("user32.dll").NewProc("SetWindowCompositionAttribute")

func legacyAcrylic(hwnd windows.HWND, enabled, dark bool) error {
	policy := [4]uint32{0, 2, 0, 0}
	if enabled {
		policy = [4]uint32{4, 0, 0x28f0f0f0, 0}
		if dark {
			policy[2] = 0x281e1e1e
		}
	}
	attr := struct {
		attribute uint32
		value     *[4]uint32
		size      uintptr
	}{19, &policy, unsafe.Sizeof(policy)}
	if err := setComposition.Find(); err != nil {
		return err
	}
	ok, _, err := setComposition.Call(uintptr(hwnd), uintptr(unsafe.Pointer(&attr)))
	if ok == 0 {
		return err
	}
	return nil
}

// Available reports whether this shell has a native compositor implementation.
func Available(theme string) bool {
	build := windows.RtlGetVersion().BuildNumber
	if theme == Blur || theme == LiquidGlass {
		return build >= 22000
	}
	switch model.BuiltinWindowsBackdrop(theme) {
	case "mica":
		return build >= 22000
	case "acrylic":
		return build >= 17763
	}
	return false
}

func Active(w *mygo.Window, theme string) bool {
	if w == nil || (theme != Blur && theme != LiquidGlass) {
		return Available(theme)
	}
	// UI thread only. A machine may support composition, yet reject it
	// for a particular window or desktop session.
	return backdrops[w] != nil && backdrops[w].frame.Kind == theme
}

func Apply(w *mygo.Window, frame Frame, mode string, border bool) error {
	return apply(w, frame, mode, border, true)
}

// SetCustomFrame leaves the silhouette to the canvas, including any gaps between sectors.
func SetCustomFrame(w *mygo.Window, custom bool) error {
	hwnd := windows.HWND(w.NativeHandle())
	policy, corners := uint32(0), uint32(2) // USEWINDOWSTYLE, ROUND
	if custom {
		policy, corners = 1, 1 // DISABLED, DONOTROUND
	}
	policyErr := windows.DwmSetWindowAttribute(hwnd, 2, unsafe.Pointer(&policy), 4)
	if windows.RtlGetVersion().BuildNumber >= 22000 {
		if err := windows.DwmSetWindowAttribute(hwnd, windows.DWMWA_WINDOW_CORNER_PREFERENCE, unsafe.Pointer(&corners), 4); err != nil && policyErr == nil {
			return err
		}
	}
	return policyErr
}

// Update keeps the current glass frame when both themes use the same material.
func Update(w *mygo.Window, previous, frame Frame, mode string, border bool) error {
	return apply(w, frame, mode, border, previous.WindowsBackdrop() != frame.WindowsBackdrop() ||
		(frame.HostBrush() && previous.Kind != frame.Kind) ||
		(previous.Kind == "contour") != (frame.Kind == "contour") ||
		previous.Radius != frame.Radius || previous.Sigma != frame.Sigma)
}

func apply(w *mygo.Window, frame Frame, mode string, border, materialChanged bool) error {
	backdrop := frame.WindowsBackdrop()
	build := windows.RtlGetVersion().BuildNumber
	hwnd := windows.HWND(w.NativeHandle())
	set := func(attribute, value uint32) error {
		return windows.DwmSetWindowAttribute(hwnd, attribute, unsafe.Pointer(&value), 4)
	}
	dark := uint32(0)
	if mode == "dark" {
		dark = 1
	}
	material := mygo.VibrancyNone
	if backdrop == "mica" && build >= 22000 {
		material = mygo.VibrancyMica
	} else if backdrop == "acrylic" && build >= 17763 {
		material = mygo.VibrancyAcrylic
	}
	if materialChanged {
		w.SetVibrancy(material)
	}
	if build >= 18985 {
		if err := set(windows.DWMWA_USE_IMMERSIVE_DARK_MODE, dark); err != nil {
			return err
		}
	}
	if err := applyBorder(w, build, backdrop, border); err != nil {
		return err
	}
	if materialChanged {
		bindBackdrop(w, frame)
		if err := SetCustomFrame(w, backdrop == Blur || frame.Kind == "contour"); err != nil && build >= 22000 {
			return err
		}
	}
	if build >= 17763 && build < 22621 {
		if build >= 22000 && materialChanged {
			mica := uint32(0)
			if material == mygo.VibrancyMica {
				mica = 1
			}
			if err := set(1029, mica); err != nil {
				return err
			}
		}
		if materialChanged || material == mygo.VibrancyAcrylic {
			return legacyAcrylic(hwnd, material == mygo.VibrancyAcrylic, mode == "dark")
		}
	}
	return nil
}

// ApplyBorder changes the outline and shadow without reapplying the Windows backdrop.
func ApplyBorder(w *mygo.Window, theme string, visible bool) error {
	backdrop := Frame{Kind: theme}.WindowsBackdrop()
	if theme == LiquidGlass && Active(w, theme) {
		backdrop = Blur
	}
	return applyBorder(w, windows.RtlGetVersion().BuildNumber, backdrop, visible)
}

func applyBorder(w *mygo.Window, build uint32, backdrop string, visible bool) error {
	// Blur carries the outline in the same clipped pass as the surface paint.
	visible = visible && backdrop != Blur
	shadow := visible && (backdrop == "" || build >= 22000)
	if w.HasShadow() != shadow {
		w.SetHasShadow(shadow)
	}
	if build < 22000 {
		return nil
	}
	color := uint32(0xffffffff)
	if !visible {
		color = 0xfffffffe
	}
	return windows.DwmSetWindowAttribute(windows.HWND(w.NativeHandle()), windows.DWMWA_BORDER_COLOR, unsafe.Pointer(&color), 4)
}
