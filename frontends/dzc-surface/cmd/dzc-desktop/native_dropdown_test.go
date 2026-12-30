package main

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/taglibrary"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/internal/windowappearance"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/patterns"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/theme"
)

func TestGlassDropdownsUseThemeOverlay(t *testing.T) {
	raw, err := json.Marshal([]*protocol.DesktopThemePackage{resolveThemePackage(nil, windowappearance.LiquidGlass)})
	if err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{"light", "dark"} {
		for _, kind := range []string{"select", "search", "tags", "suggestions", "imported-tags"} {
			t.Run(mode+"/"+kind, func(t *testing.T) {
				n := &nativeMain{session: t.Context(), theme: windowappearance.LiquidGlass, mode: mode, windows11: true,
					preferences: map[string]string{"app.language": "en", "app.surface_opacity": "0"}}
				if kind == "imported-tags" {
					n = sampleSkinWindow(t, "custom:"+windowappearance.LiquidGlass, mode, "wallpaper", string(raw))
				} else {
					n.configureThemes(n.theme, "", "")
				}
				n.preferences[nativeContextMenuOpacity.key] = "0"
				n.presentation = newNativePresentation()
				n.syncNativeView()
				kit, ok := n.builtinRecipeKit()
				if !ok {
					t.Fatal("no menu recipe")
				}
				want := kit.DesktopOverlay("menu", theme.WidgetStyle{}, true).Fill
				tags := kind == "tags" || kind == "imported-tags"
				trigger := "picker"
				viewFn := func() {
					c := ui.Current()
					n.applyWindowTheme(c, n.preset().Tokens())
					ui.Box().Style(style.Width(style.Fill), style.Height(style.Fill), style.Background(style.Hex("#ef3950")))
					ui.Column().Style(style.Position(style.Absolute), style.Left(8), style.Top(8), style.Width(264)).Children(func() {
						if kind == "suggestions" {
							search := n.bindClipboardSearch(c)
							trigger = search.Label
							n.drawClipboardSearch(c, n.mainToolbar(), search)
							return
						}
						value := ui.NewSignal("goal")
						choices := []patterns.SelectOption{{Label: "goal", Value: "goal"}, {Label: "sensitive", Value: "sensitive"}, {Label: "Other", Value: "Other"}}
						if kind == "select" {
							n.mainInputs().Select(c, value, "picker", choices, false)
						} else {
							n.mainInputs().SearchSelect(c, patterns.SearchSelectOptions{Label: "picker", Value: value, Choices: choices})
						}
					})
				}
				if kind == "suggestions" || tags {
					if kind != "imported-tags" {
						setHistoryState(&n.history, protocol.RuntimeState{ServiceInstanceId: "fixture"})
					}
					seedTagCatalog(t, &n.tagCatalog, map[string]uint64{"goal": 1, "sensitive": 160, "Other": 0})
				}
				if tags {
					n.tagLibrary = &nativeTagLibrary{Navigation: taglibrary.Navigation{Sort: "time", Selected: "goal"}}
					viewFn = n.windowContent()
					trigger = n.text("tags") + ": goal"
				}
				view := ui.NewTester(viewFn, 430, 450)
				if err := view.Click(trigger); err != nil {
					t.Fatal(err)
				}
				view.Advance(400 * time.Millisecond)
				row, ok := view.Find("sensitive")
				if !ok {
					t.Fatalf("option not visible: %v", view.Texts())
				}
				// Sample between the text and the count at the trailing edge.
				x, y := row.X+row.W*0.7, row.Center().Y
				for _, opacity := range []int{0, 21, 65, 100} {
					n.surfaceOpacityDraft = &opacity
					n.syncNativeView()
					view.Frame()
					view.Advance(nativeAppearanceMotion)
					pixel := view.Image().RGBAAt(int(x), int(y))
					near := func(a, b uint8) bool { return max(a, b)-min(a, b) <= 3 }
					if pixel.A != 255 || !near(pixel.R, want[0]) || !near(pixel.G, want[1]) || !near(pixel.B, want[2]) {
						t.Fatalf("at %d%%, dropdown at (%v,%v) has backing %+v, want %v", opacity, x, y, pixel, want)
					}
				}
			})
		}
	}
}
