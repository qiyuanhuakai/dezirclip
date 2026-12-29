package main

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestLiquidGlassDesktopTransparency(t *testing.T) {
	for _, mode := range []string{"light", "dark"} {
		for _, pane := range []string{"appearance", "history", "compact"} {
			n := sampleSkinWindow(t, "liquid-glass", mode, pane, "")
			n.preferences["app.surface_opacity"] = "0"
			view := ui.NewTester(n.windowContent(), 420, 610)
			view.Advance(350 * time.Millisecond)
			for _, pct := range []int{0, 65, 100, 0} {
				n.surfaceOpacityDraft = &pct
				n.syncNativeView()
				view.Advance(350 * time.Millisecond)
				img := view.Image()
				if (n.materialInfo.Peek().Effective == "transparent") != (pct == 0) {
					t.Fatalf("%s %s %d%% reported %+v", mode, pane, pct, n.materialInfo.Peek())
				}
				// Empty areas in the toolbar, content face and gutter. The
				// renderer has no desktop pixels. Alpha 255 here obscures DWM.
				bar, face, gutter := img.RGBAAt(180, 23), img.RGBAAt(270, 142), img.RGBAAt(5, 216)
				if pct == 0 && (bar.A != 0 || face.A != 0 || gutter.A != 0) ||
					pct == 100 && (bar.A < 250 || face.A < 250) {
					t.Errorf("%s %s %d%%: bar=%v face=%v gutter=%v", mode, pane, pct, bar, face, gutter)
				}
			}
			for _, prefs := range []ui.Preferences{{HighContrast: true}, {ReduceTransparency: true}} {
				view.SetPreferences(prefs)
				view.Advance(350 * time.Millisecond)
				if sample := view.Image().RGBAAt(180, 23); sample.A != 255 {
					t.Errorf("%s %s: accessible bar is translucent: %v", mode, pane, sample)
				}
			}
		}
	}
}

func TestLiquidGlassImageOpacitySwitchesSampler(t *testing.T) {
	n := sampleSkinWindow(t, "liquid-glass", "light", "wallpaper", "")
	n.preferences["app.surface_opacity"] = "65"
	view := ui.NewTester(n.windowContent(), 420, 610)
	for _, pct := range []int{100, 45, 0, 100} {
		n.background.opacityDraft = &pct
		n.syncNativeView()
		view.Advance(350 * time.Millisecond)
		bar := view.Image().RGBAAt(180, 23)
		lens := n.materialInfo.Peek().Effective == "mygo-glass"
		if (pct == 100) != lens || (pct == 100) != (bar.A == 255) {
			t.Errorf("background %d%%: bar=%v glass=%t", pct, bar, lens)
		}
	}
	zero := 0
	n.surfaceOpacityDraft = &zero
	n.syncNativeView()
	view.Advance(350 * time.Millisecond)
	if n.materialInfo.Peek().Effective != "transparent" {
		t.Fatal("zero opacity left the image sampler active")
	}
}
