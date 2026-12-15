package main

import (
	"image"
	"strconv"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestWaylandTintPaintsMainAndPreviewWithoutChangingSliderValues(t *testing.T) {
	t.Setenv("WAYLAND_DISPLAY", "wayland-test")
	for _, theme := range []string{"mica", "acrylic"} {
		for _, mode := range []string{"light", "dark"} {
			t.Run(theme+"/"+mode, func(t *testing.T) {
				n := nativeMain{theme: theme, mode: mode, preferences: map[string]string{
					"app.surface_opacity": "65", "app.preview_opacity": "65", backgroundSetting: "image.png",
				}}
				setHistoryInstance(&n.history, "test-host")
				main := ui.NewTester(n.windowContent(), 360, 400)
				a := n.previewAppearance()
				slider := ui.NewSignal(a.Opacity)
				preview := ui.NewTester(func() { a.panel(ui.Current(), slider.Get) }, 360, 160)
				neutral := 240
				if theme == "acrylic" {
					neutral = 222
				}
				for _, step := range []struct{ percent, alpha int }{{65, neutral}, {0, 0}, {100, 255}} {
					n.preferences["app.surface_opacity"] = strconv.Itoa(step.percent)
					n.syncNativeView()
					main.Frame()
					main.Advance(nativeAppearanceMotion)
					slider.Set(step.percent)
					preview.Frame()
					if got, popup := main.Image().RGBAAt(340, 380).A, preview.Image().RGBAAt(180, 152).A; int(got) != step.alpha || got != popup {
						t.Fatalf("at %d%% painted main %d, preview %d, want %d", step.percent, got, popup, step.alpha)
					}
					if n.currentSurfaceOpacity() != step.percent || n.previewAppearance().Opacity != 65 {
						t.Fatal("Wayland material leaked into the preference or the other slider")
					}
				}
				n.preferences["app.surface_opacity"] = "65"
				n.background = nativeBackground{key: n.backgroundKey(n.history.State()),
					bitmap: ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 2, 2)))}
				n.syncNativeView()
				main.Frame()
				main.Advance(nativeAppearanceMotion)
				if got := main.Image().RGBAAt(340, 380).A; got != 166 {
					t.Fatalf("user background tint %d, want 166", got)
				}
			})
		}
	}
}
