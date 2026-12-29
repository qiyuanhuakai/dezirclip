package windowappearance

import (
	"runtime"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/internal/model"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/desktop"
	nativerecipes "github.com/qiyuanhuakai/deziro-ui/packages/ui-presets/recipes/native"
)

// Blur is a V3 material. Its compatibility palette is Acrylic, but its
// window must never acquire the system Acrylic brush or rectangular shadow.
const Blur = "blur"
const LiquidGlass = "liquid-glass"

// CanvasCorners keeps the X11 input shape, painted surface and host clip aligned.
func (f Frame) CanvasCorners() bool {
	return f.Kind == Blur || f.Kind == LiquidGlass && f.skin != nil && !SystemGlass(f.Kind)
}

// HostBrush uses a rounded Windows composition visual under the canvas.
// NSGlassEffectView owns the entire window on supported versions of macOS.
func (f Frame) HostBrush() bool {
	return f.Kind == Blur || (f.Kind == LiquidGlass && f.skin != nil && runtime.GOOS == "windows" && Available(LiquidGlass))
}

// Frame describes the part of a surface which sits behind the MyGo canvas.
// Dimensions are in DIPs, like the recipe and the foreground outline.
type Frame struct {
	Kind          string  `json:"BaseTheme"`
	Radius, Sigma float32 `json:"-"`
	skin          *desktop.Skin
	// Zero value preserves full strength for frames with no slider.
	glassTransparency int
	refraction        bool
}

func (f Frame) WithRefraction(enabled bool) Frame {
	f.refraction = enabled && f.Kind == LiquidGlass
	return f
}

// WithGlassOpacity seeds the platform layer before the first visible frame.
// Opacity never participates in SameGeometry.
func (f Frame) WithGlassOpacity(percent int) Frame {
	if f.Kind == LiquidGlass {
		f.glassTransparency = 100 - min(100, max(0, percent))
	}
	return f
}

func (f Frame) UpdateGlass(w *mygo.Window, percent int) {
	if f.Kind == LiquidGlass && w != nil && !w.IsDestroyed() {
		updateGlass(w, min(100, max(0, percent)))
	}
}

// Builtin resolves names received over the desktop surface bridge.
// Only the local, versioned catalogue can supply geometry over these paths.
func Builtin(id, mode string) Frame {
	if skin, ok := nativerecipes.Skin(id); ok {
		return Resolve(id, mode, &skin)
	}
	return Frame{Kind: id}
}

func Resolve(base, mode string, skin *desktop.Skin) Frame {
	if skin != nil && (skin.Material() == Blur || skin.Material() == LiquidGlass) {
		w, err := skin.Window(mode, true)
		if err != nil {
			return Frame{}
		}
		return Frame{Kind: skin.Material(), Radius: w.Radius, Sigma: w.BackdropBlur, skin: skin}
	}
	return Frame{Kind: base, skin: skin}
}

// SameGeometry ignores recipes that differ only in paint. Changing a color
// or dragging a slider must not recreate the compositor target.
func (f Frame) SameGeometry(other Frame) bool {
	return f.Kind == other.Kind && f.Radius == other.Radius && f.Sigma == other.Sigma
}

// Panel uses the same window paint and corner as the history view, with a
// live tint so a preview slider keeps pointer capture throughout a drag.
func (f Frame) Panel(panel ui.Element, w *mygo.Window, mode string, opacity func() int) ui.Element {
	if f.skin == nil || !f.CanvasCorners() {
		return panel
	}
	if f.Kind == LiquidGlass {
		// Keep the live opacity and content layout owned by the panel.
		return panel.Style(style.Radius(f.Radius), style.Overflow(style.Clip), desktop.GlassRim(ui.Current(), panel, mode == "dark", opacity))
	}
	paint, err := f.skin.Backdrop(mode, Active(w, f.Kind))
	if err != nil {
		return panel
	}
	panel.Style(style.Radius(f.Radius), style.Overflow(style.Clip), style.Background(style.Transparent))
	panel.MaterialFunc(func() ui.Material {
		current := paint
		current.Opacity = opacity()
		return current
	})
	return panel
}

func (f Frame) WindowsBackdrop() string {
	if f.HostBrush() {
		return Blur
	}
	return model.BuiltinWindowsBackdrop(f.Kind)
}
