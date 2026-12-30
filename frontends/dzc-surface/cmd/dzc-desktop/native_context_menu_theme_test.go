package main

import (
	"encoding/json"
	"image/color"
	"strconv"
	"testing"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/internal/windowappearance"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-presets/recipes"
)

func TestLiquidGlassHistoryMenuOpacityControlsPaintAtBothLevels(t *testing.T) {
	for _, mode := range []string{"light", "dark"} {
		n := nativeMain{session: t.Context(), theme: windowappearance.LiquidGlass, mode: mode,
			preferences: map[string]string{"app.language": "en", "app.surface_opacity": "0", "app.preview_opacity": "17"}}
		n.configureThemes(n.theme, "", "")
		setHistoryInstance(&n.history, "fixture")
		row := protocol.DesktopEntry{Id: 18, ContentType: "image", Tags: []string{}}
		setHistoryRows(&n.history, []protocol.DesktopEntry{row})
		if !n.glassContextMenu() || n.glassMenuAppearance(false).Root.Panel.Fill[3] != 245 {
			t.Fatal("menu should default to 96% even on a transparent surface")
		}
		for _, percent := range []int{0, 25, 96, 100} {
			n.preferences[nativeContextMenuOpacity.key] = strconv.Itoa(percent)
			look := n.glassMenuAppearance(false)
			want := uint8((255*percent + 50) / 100)
			if look.Root.Panel.Fill[3] != want || look.Submenu.Panel.Fill[3] != want || n.glassMenuAppearance(true).Submenu.Panel.Fill[3] != 255 {
				t.Fatalf("%s %d%% menu alpha or accessible fallback mismatch", mode, percent)
			}
			if percent == 0 {
				continue
			}
			// A glass shader can override the declared fill. Check real pixels
			// over a contrasting backing instead of only inspecting the recipe.
			bg := style.Hex("#e7695b")
			view := ui.NewTester(func() {
				c := ui.Current()
				n.applyWindowTheme(c, n.preset().Tokens())
				ui.Box().Style(style.Width(style.Fill), style.Height(style.Fill), style.Background(bg))
				anchor := ui.ButtonBase().Label("Clipboard entry").Style(style.Width(100), style.Height(32), style.Position(style.Absolute), style.Left(8), style.Top(4))
				n.entryMenu(c, anchor, row, n.history.Generation())
			}, 440, 416)
			if err := view.RightClick("Clipboard entry"); err != nil {
				t.Fatal(err)
			}
			view.Advance(400 * time.Millisecond)
			pixels := view.Image()
			fill := look.Root.Panel.Fill
			matches := func(have, fg, back uint8) bool {
				delta := int(have) - (int(fg)*int(want)+int(back)*(255-int(want)))/255
				return delta >= -4 && delta <= 4
			}
			total := 0
			for y := 0; y < pixels.Bounds().Dy(); y += 3 {
				for x := 0; x < pixels.Bounds().Dx(); x += 3 {
					p := pixels.RGBAAt(x, y)
					if matches(p.R, fill[0], bg.R) && matches(p.G, fill[1], bg.G) && matches(p.B, fill[2], bg.B) {
						total++
					}
				}
			}
			if total < 500 {
				t.Fatalf("%s %d%% menu paint has only %d samples matching selected tint", mode, percent, total)
			}
			view.Key(0, ui.KeyEnd)
			view.Key(0, ui.KeyRight)
			view.Key(0, ui.KeyEnd)
			if !view.Focused(n.text("privacy_rules_manage")) {
				t.Fatal("could not navigate into privacy submenu")
			}
			n.closeMenus()
		}
	}
}

func TestNativePortableHistoryMenuKeepsItsPrivacySubmenuAndRootActions(t *testing.T) {
	raw, err := recipes.Read("macos")
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	light := doc["modes"].(map[string]any)["light"].(map[string]any)
	menu := light["recipes"].(map[string]any)["menu"].(map[string]any)
	menu["default"].(map[string]any)["fill"] = "warning"
	fill := style.Hex(light["tokens"].(map[string]any)["warning"].(string))
	encoded, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	recipe := json.RawMessage(encoded)
	catalog, err := json.Marshal([]protocol.DesktopThemePackage{{
		Format: "dezirclip-theme", Version: 2, Id: "menu-test",
		Name: "Menu test", Base: "macos", Recipe: &recipe,
	}})
	if err != nil {
		t.Fatal(err)
	}

	const selection = "custom:menu-test"
	n := nativeMain{session: t.Context(), theme: selection, mode: "light", preferences: map[string]string{"app.language": "en"}}
	n.configureThemes(selection, "", string(catalog))
	setHistoryInstance(&n.history, "fixture")
	row := protocol.DesktopEntry{Id: 17, ContentType: "text", Tags: []string{}}
	setHistoryRows(&n.history, []protocol.DesktopEntry{row})
	view := ui.NewTester(func() {
		c := ui.Current()
		anchor := ui.ButtonBase().Label("Clipboard entry").Style(style.Width(120), style.Height(36),
			style.Position(style.Absolute), style.Right(8), style.Bottom(8)).AutoFocus()
		n.entryMenu(c, anchor, row, n.history.Generation())
	}, 305, 206)
	if err := view.RightClick("Clipboard entry"); err != nil || !n.menuActive() {
		t.Fatalf("the real history menu did not open: %v", err)
	}
	pixels := view.Image()
	want := color.RGBA{R: fill.R, G: fill.G, B: fill.B, A: fill.A}
	var found bool
	for y := pixels.Bounds().Min.Y; y < pixels.Bounds().Max.Y && !found; y++ {
		for x := pixels.Bounds().Min.X; x < pixels.Bounds().Max.X; x++ {
			if pixels.RGBAAt(x, y) == want {
				found = true
				break
			}
		}
	}
	if !found {
		t.Fatal("history menu did not use the portable menu recipe")
	}

	view.Key(0, ui.KeyEnd)
	privacy := n.text("privacy_management")
	if !view.Focused(privacy) {
		t.Fatal("keyboard navigation did not reveal the privacy branch in the short root menu")
	}
	view.Key(0, ui.KeyRight)
	view.Key(0, ui.KeyEnd)
	manage := n.text("privacy_rules_manage")
	action, ok := view.AccessByRole(ui.RoleMenuItem, manage)
	if !ok || !action.Focused || action.Bounds.Y < 6 || action.Bounds.Y+action.Bounds.H > 200 {
		t.Fatalf("the privacy submenu action did not scroll within the same window: %+v", action)
	}
	view.Key(0, ui.KeyEscape)
	if !n.menuActive() || !view.Focused(privacy) {
		t.Fatal("closing the submenu did not restore focus to the root")
	}
	for range 4 {
		view.Key(0, ui.KeyUp)
	}
	if !view.Focused(n.text("delete", "Delete entry")) {
		t.Fatal("the Delete action did not stay in the root menu")
	}
	view.Key(0, ui.KeyEscape)
	if n.menuActive() || !view.Focused("Clipboard entry") {
		t.Fatal("closing the root menu did not restore focus to the entry")
	}
}
