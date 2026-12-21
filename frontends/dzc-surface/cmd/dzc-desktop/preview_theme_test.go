package main

import (
	"encoding/json"
	"image"
	"image/color"
	"testing"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/internal/windowappearance"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-presets"
)

func TestPortablePreviewToolbarRetainsActionsAndRespondsToRecipeOnlyChanges(t *testing.T) {
	raw, err := presets.ReadRecipe("macos")
	if err != nil {
		t.Fatal(err)
	}
	var document map[string]any
	if err := json.Unmarshal(raw, &document); err != nil {
		t.Fatal(err)
	}
	mode := document["modes"].(map[string]any)["light"].(map[string]any)
	recipes := mode["recipes"].(map[string]any)
	button := recipes["button"].(map[string]any)
	primary := recipes["primaryButton"].(map[string]any)
	button["default"].(map[string]any)["fill"] = "warning"
	button["hover"] = map[string]any{"fill": "success"}
	primary["default"].(map[string]any)["fill"] = "warning"
	token := func(role string) color.RGBA {
		c := style.Hex(mode["tokens"].(map[string]any)[role].(string))
		return color.RGBA{R: c.R, G: c.G, B: c.B, A: c.A}
	}
	catalog := func() string {
		raw, err := json.Marshal(document)
		if err != nil {
			t.Fatal(err)
		}
		recipe := json.RawMessage(raw)
		raw, err = json.Marshal([]protocol.DesktopThemePackage{{
			Format: "dezirclip-theme", Version: 2, Id: "viewer", Name: "Viewer", Base: "macos", Recipe: &recipe,
		}})
		if err != nil {
			t.Fatal(err)
		}
		return string(raw)
	}
	assertFill := func(view *ui.Tester, label string, want color.RGBA) ui.AccessInfo {
		t.Helper()
		node, ok := view.AccessByRole(ui.RoleButton, label)
		if !ok || node.Bounds.W <= 0 || node.Offscreen {
			t.Fatalf("%q is not a reachable button: %+v", label, node)
		}
		got := view.Image().RGBAAt(int(node.Bounds.X+4), int(node.Bounds.Center().Y))
		if got != want {
			t.Fatalf("%q fill = %v, want %v", label, got, want)
		}
		return node
	}

	settings := map[string]string{
		"app.theme": "custom:viewer", "app.color_mode": "light", "app.language": "en",
		"app.portable_themes": catalog(),
	}
	main := nativeMain{mode: "light", preferences: settings}
	// The app receives the new catalog before publishing the associated preference values.
	main.preferences = map[string]string{"app.language": "en"}
	main.configureThemes(settings["app.theme"], "", settings["app.portable_themes"])
	main.theme, main.preferences = settings["app.theme"], settings
	a := main.previewAppearance()
	busy := ui.NewSignal(false)
	pinCount, closeCount := 0, 0
	opacity := previewOpacityControl{value: 65}
	hover := ui.NewTester(func() {
		c := ui.Current()
		a.panel(c, opacity.displayed).Children(func() {
			options := a.hoverToolbarOptions(false, func() { pinCount++ }, func() { closeCount++ })
			options.Actions[0].DisabledWhen = busy.Get
			opacity.drawToolbar(c, a, options)
		})
	}, 300, 160)
	pin := assertFill(hover, a.Pin, token("warning"))
	hover.MoveTo(pin.Bounds.Center())
	assertFill(hover, a.Pin, token("success"))
	busy.Set(true)
	hover.Frame()
	if pin, ok := hover.AccessByRole(ui.RoleButton, a.Pin); !ok || !pin.Disabled {
		t.Fatalf("pending pin action remains enabled: %+v", pin)
	}
	_ = hover.Click(a.Pin)
	if pinCount != 0 {
		t.Fatal("pending pin action was invoked")
	}
	busy.Set(false)
	hover.Frame()
	if err := hover.Click(a.Pin); err != nil || pinCount != 1 {
		t.Fatalf("pin action = %d, err = %v", pinCount, err)
	}
	if err := hover.Click(a.Close); err != nil || closeCount != 1 {
		t.Fatalf("close action = %d, err = %v", closeCount, err)
	}

	resolved := resolveNativeSurfaceAppearance(settings, false)
	pinned := &pinnedPreview{
		ticket: pinPreviewRequest{Appearance: a}, opacity: previewOpacityControl{value: 65},
		body: &previewBody{bitmap: ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 260, 190)))},
	}
	pinned.applyAppearance(resolved)
	view := ui.NewTester(pinned.view, 280, 250)
	if close := assertFill(view, a.Close, token("warning")); !close.Selected {
		t.Fatal("the pinned action lost its selected state")
	}
	if err := view.Click(a.Actual); err != nil {
		t.Fatal(err)
	}
	slider, ok := view.AccessByRole(ui.RoleSlider, a.OpacityLabel)
	if !ok || slider.Offscreen || slider.Bounds.X+slider.Bounds.W > 280 {
		t.Fatalf("opacity control cannot be reached in a narrow window: %+v", slider)
	}
	view.ClickAt(ui.Point{X: slider.Bounds.X + slider.Bounds.W/3, Y: slider.Bounds.Center().Y})
	previous := pinned.opacity.value
	if previous < 20 || previous > 45 {
		t.Fatalf("unexpected slider value after a click: %d", previous)
	}

	primary["default"].(map[string]any)["fill"] = "success"
	settings["app.portable_themes"] = catalog()
	resolved = resolveNativeSurfaceAppearance(settings, false)
	if materialChanged, skinChanged := pinned.applyAppearance(resolved); materialChanged || !skinChanged {
		t.Fatalf("a recipe-only change did not invalidate the pinned toolbar: material=%t skin=%t", materialChanged, skinChanged)
	}
	pinned.presentation.appearance.Notify()
	view.Frame()
	view.MoveTo(ui.Point{X: 1, Y: 1})
	assertFill(view, a.Close, token("success"))
	if scale, fit := pinned.imageView.Zoom(); fit || scale != 1 || pinned.opacity.value != previous {
		t.Fatalf("recipe refresh reset local preview controls: scale=%g fit=%t opacity=%d", scale, fit, pinned.opacity.value)
	}
	if materialChanged, skinChanged := pinned.applyAppearance(resolved); materialChanged || skinChanged {
		t.Fatalf("the unchanged recipe unnecessarily invalidated the pinned toolbar: material=%t skin=%t", materialChanged, skinChanged)
	}
}

func TestPinnedPreviewTracksLanguageWithoutReplacingTheMaterial(t *testing.T) {
	pinned := &pinnedPreview{}
	settings := map[string]string{"app.language": "en", "app.theme": "liquid-glass"}
	pinned.applyAppearance(resolveNativeSurfaceAppearance(settings, false))
	if pinned.ticket.Appearance.Title != "Preview" {
		t.Fatal("missing English title")
	}
	settings["app.language"] = "tw"
	material, skin := pinned.applyAppearance(resolveNativeSurfaceAppearance(settings, false))
	a := pinned.ticket.Appearance
	if material || !skin || a.Title != "內容預覽" || a.Language != "tw" || a.Close != mainLanguage("tw").text("preview_toolbar_close") {
		t.Fatalf("language change in pinned preview: %q %q, material=%v skin=%v", a.Title, a.Close, material, skin)
	}
}

func TestFloatingOpacityDragKeepsPointerAcrossMaterialUpdates(t *testing.T) {
	for _, material := range []string{"painted", "system-glass"} {
		t.Run(material, func(t *testing.T) {
			a := previewAppearance{Frame: windowappearance.Frame{Kind: "liquid-glass"}, OpacityLabel: "Opacity", Pin: "Pin", Close: "Close"}
			control := &previewOpacityControl{value: 65}
			mounts, tint := 0, 0
			var apply func(style.Color, int)
			if material == "system-glass" {
				apply = func(_ style.Color, percent int) { tint = percent }
			}
			view := ui.NewTester(func() {
				c := ui.Current()
				ui.Dynamic(func() {
					mounts++
					a.renderPanel(c, control.displayed, apply).Children(func() {
						control.drawToolbar(c, a, a.hoverToolbarOptions(false, nil, nil))
					})
				})
			}, 380, 170)
			slider, ok := view.AccessByRole(ui.RoleSlider, a.OpacityLabel)
			if !ok {
				t.Fatal("missing opacity slider")
			}
			point := func(x float32) ui.Point {
				return ui.Point{X: slider.Bounds.X + slider.Bounds.W*x, Y: slider.Bounds.Center().Y}
			}
			view.Press(point(.2), 0)
			view.Frame()
			for _, step := range []struct {
				x        float32
				min, max int
			}{
				{.2, 5, 25}, {.5, 45, 55}, {.85, 80, 100}, {.35, 20, 40},
			} {
				view.MoveTo(point(step.x))
				view.Frame()
				if control.value < step.min || control.value > step.max || mounts != 1 ||
					apply != nil && tint != control.value {
					t.Fatalf("at %.2f: opacity=%d tint=%d toolbar mounts=%d", step.x, control.value, tint, mounts)
				}
			}
			view.Release(point(.35))
			before := control.value
			view.MoveTo(point(.9))
			view.Frame()
			if control.value != before {
				t.Fatal("moving after release adjusted the opacity")
			}
		})
	}
}
