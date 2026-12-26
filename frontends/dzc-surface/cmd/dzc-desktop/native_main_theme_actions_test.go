package main

import (
	"encoding/json"
	"strconv"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-presets"
)

func TestNativeAppearanceGroupsThemesInBothSettingsLayouts(t *testing.T) {
	for _, width := range []int{380, 900} {
		t.Run(strconv.Itoa(width), func(t *testing.T) {
			n := nativeMain{
				showSettings: true, settingsSection: "appearance", theme: "macos", mode: "dark",
				preferences:    map[string]string{"app.language": "en"},
				importedThemes: []protocol.DesktopThemePackage{{Id: "studio", Name: "Studio theme", Base: "macos"}},
				fontChoices:    &nativeFontChoices{},
			}
			view := ui.NewTester(n.windowContent(), float32(width), 900)
			if width < nativeSplitWidth {
				if err := view.Click(n.text("appearance_settings")); err != nil {
					t.Fatal(err)
				}
			}
			heading, ok := view.Find(n.text("visual_theme"))
			action, actionOK := view.Find(n.text("theme_import"))
			retro, retroOK := view.Find(n.text("theme_retro"))
			mica, micaOK := view.Find(n.text("theme_mica"))
			imported, importedOK := view.Find("Studio theme")
			if !ok || !actionOK || !retroOK || !micaOK || !importedOK {
				t.Fatalf("missing appearance controls: %v", view.Texts())
			}
			if heading.Y != action.Y || action.X < heading.X+heading.W/2 || action.Y >= retro.Y || retro.Y != mica.Y ||
				retro.X+retro.W > mica.X || imported.Y <= retro.Y {
				t.Fatalf("appearance controls overlap or are out of order: heading=%+v action=%+v retro=%+v mica=%+v imported=%+v",
					heading, action, retro, mica, imported)
			}
			if view.HasText(n.text("theme_export")) || view.HasText(n.text("theme_delete")) {
				t.Fatal("imported theme actions are shown with a built-in theme selected")
			}
			n.theme = "custom:studio"
			n.syncNativeView()
			view.Frame()
			export, exportOK := view.Find(n.text("theme_export"))
			remove, removeOK := view.Find(n.text("theme_delete"))
			if !exportOK || !removeOK || export.Y <= imported.Y || remove.Y != export.Y {
				t.Fatalf("imported theme actions are missing or misplaced: export=%+v remove=%+v", export, remove)
			}
		})
	}
}

func TestNativePortableThemePreviewsBothModesAndRestoresTheBuiltIn(t *testing.T) {
	raw, err := presets.ReadRecipe("macos")
	if err != nil {
		t.Fatal(err)
	}
	recipe := json.RawMessage(raw)
	entry := protocol.DesktopThemePackage{
		Format: "dezirclip-theme", Version: 2, Id: "paper", Name: "Imported paper", Base: "mica", Recipe: &recipe,
	}
	compiled, err := readPortableTheme(entry)
	if err != nil {
		t.Fatal(err)
	}
	preview := &nativeThemeFilePreview{inspection: protocol.ThemeInspection{Theme: entry}, recipe: compiled}
	n := nativeMain{theme: "mica", mode: "dark", preferences: map[string]string{"app.language": "en"}}
	dialog := ui.NewTester(func() { n.drawThemeFilePreview(ui.Current(), preview) }, 360, 480)
	for _, label := range []string{entry.Name, n.text("theme_preview_light"), n.text("theme_preview_dark"), n.text("theme_import"), n.text("common_cancel")} {
		if bounds, ok := dialog.Find(label); !ok || bounds.H <= 0 {
			t.Fatalf("portable theme preview is missing %q: %v", label, dialog.Texts())
		}
	}
	if n.theme != "mica" {
		t.Fatal("preview selected the portable theme before confirmation")
	}

	catalog, err := json.Marshal([]protocol.DesktopThemePackage{entry})
	if err != nil {
		t.Fatal(err)
	}
	n.configureThemes("custom:paper", "", string(catalog))
	n.theme = "custom:paper"
	n.preferences["app.portable_themes"] = string(catalog)
	n.mode = "light"
	light := n.preset().Tokens().Background
	n.mode = "dark"
	if dark := n.preset().Tokens().Background; light == dark || n.importedTheme.recipe == nil {
		t.Fatalf("portable recipe did not reach the selected theme: light=%q dark=%q", light, dark)
	}
	n.configureThemes("mica", "[]", "[]")
	n.theme = "mica"
	if n.importedTheme == nil || n.importedTheme.skin == nil || n.importedTheme.skin.Material() != "mica" || n.preset().Tokens().Background != presets.Select("mica", "dark").Tokens().Background {
		t.Fatal("built-in palette did not recover after removing the portable theme")
	}
}
