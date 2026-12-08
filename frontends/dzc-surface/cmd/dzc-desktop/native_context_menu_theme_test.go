package main

import (
	"encoding/json"
	"image/color"
	"testing"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-presets/recipes"
)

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
		kit := n.mainKit()
		anchor := ui.ButtonBase().Label("Clipboard entry").Style(style.Width(120), style.Height(36),
			style.Position(style.Absolute), style.Right(8), style.Bottom(8)).AutoFocus()
		n.entryMenu(c, kit, anchor, row, n.history.Generation())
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
