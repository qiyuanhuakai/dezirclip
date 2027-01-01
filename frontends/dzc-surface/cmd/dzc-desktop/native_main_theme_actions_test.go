package main

import (
	"encoding/json"
	"strconv"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-presets"
)

func TestNativeAppearanceThemePickerStaysBounded(t *testing.T) {
	for _, width := range []int{380, 900} {
		t.Run(strconv.Itoa(width), func(t *testing.T) {
			n := nativeMain{
				showSettings: true, settingsSection: "appearance", theme: "macos", mode: "dark",
				preferences:    map[string]string{"app.language": "en"},
				importedThemes: []protocol.DesktopThemePackage{{Id: "studio", Name: "Studio theme", Base: "macos", Version: 1}},
				fontChoices:    &nativeFontChoices{},
			}
			view := ui.NewTester(n.windowContent(), float32(width), 900)
			click := func(label string) {
				t.Helper()
				if err := view.Click(label); err != nil {
					t.Fatal(err)
				}
				view.Advance(time.Second)
			}
			if width < nativeSplitWidth {
				click(n.text("appearance_settings"))
			}
			bounds := func(label string) ui.Rect {
				t.Helper()
				r, ok := view.Find(label)
				if !ok || r.H <= 0 || r.X < 0 || r.X+r.W > float32(width)+1 {
					t.Fatalf("%q missing or clipped: %+v", label, r)
				}
				return r
			}
			heading, action := bounds(n.text("visual_theme")), bounds(n.text("theme_import"))
			if heading.X+heading.W > action.X || view.HasText("Studio theme") || view.HasText(n.text("theme_retro")) {
				t.Fatalf("unexpected theme grid or overlap: %+v %+v", heading, action)
			}
			click(n.text("theme_manage"))
			if view.HasText(n.text("theme_export")) || view.HasText(n.text("theme_delete")) {
				t.Fatal("imported theme actions are shown with a built-in theme selected")
			}
			click(n.text("theme_manage"))
			n.theme = "custom:studio"
			var err error
			n.importedTheme, err = compileDesktopTheme(&n.importedThemes[0])
			if err != nil {
				t.Fatal(err)
			}
			n.syncNativeView()
			view.Advance(time.Second)
			current := bounds("Studio theme")
			next := bounds(n.text("mode_system"))
			if current.Y <= action.Y || next.Y-current.Y > 130 || view.HasText(n.text("theme_export")) || view.HasText(n.text("theme_export_reader")) {
				t.Fatalf("management should be folded by default: %+v to %+v", current, next)
			}
			for i := 1; i < maxImportedThemes; i++ {
				n.importedThemes = append(n.importedThemes, protocol.DesktopThemePackage{Id: "custom-" + strconv.Itoa(i), Name: "Saved theme " + strconv.Itoa(i), Base: "macos"})
			}
			n.syncNativeView()
			view.Advance(time.Second)
			if after := bounds(n.text("mode_system")); after.Y != next.Y || view.HasText("Saved theme 31") {
				t.Fatalf("growing the catalog moved the settings: %+v to %+v", next, after)
			}
			t.Logf("theme area %.0f DIP with 1 or %d imports", next.Y-heading.Y, maxImportedThemes)
			click(n.text("theme_manage"))
			export, remove := bounds(n.text("theme_export")), bounds(n.text("theme_delete"))
			if export.Y <= current.Y || (remove.Y == export.Y && export.X+export.W > remove.X) || !view.HasText(n.text("theme_limit_reached")) {
				t.Fatalf("theme actions or import limit misplaced: %+v %+v", export, remove)
			}
			click(n.text("theme_manage"))
			if after := bounds(n.text("mode_system")); after.Y != next.Y {
				t.Fatalf("management did not collapse, got %v want %v", after, next)
			}
		})
	}
}

func TestNativeThemePickerUsesIDsAndOnlyCommitsAChoice(t *testing.T) {
	n := nativeMain{theme: "macos", mode: "light", preferences: map[string]string{"app.language": "en"}}
	n.importedThemes = []protocol.DesktopThemePackage{{Id: "a", Name: "Paper"}, {Id: "b", Name: "Paper"}, {Id: "m", Name: n.text("theme_mica")}}
	for i := 3; i < maxImportedThemes; i++ {
		n.importedThemes = append(n.importedThemes, protocol.DesktopThemePackage{Id: "t-" + strconv.Itoa(i), Name: "Gallery " + strconv.Itoa(i)})
	}
	current := ui.NewSignal("macos")
	busy := ui.NewSignal(false)
	var saved []string
	view := ui.NewTester(func() {
		n.themePicker(ui.Current(), n.themeCatalog(), current, busy.Get, func(value string) { saved = append(saved, value) })
	}, 344, 452)
	click := func(label string) {
		t.Helper()
		if err := view.Click(label); err != nil {
			t.Fatal(err)
		}
		view.Advance(200 * time.Millisecond)
	}
	click(n.text("visual_theme"))
	if !view.HasText(n.text("theme_retro")) || !view.HasText(n.text("theme_mica")+" · m") {
		t.Fatal("built-ins or colliding names missing")
	}
	view.Type("pap")
	view.Frame()
	if len(saved) > 0 || !view.HasText("Paper · a") || !view.HasText("Paper · b") || view.HasText("Gallery 31") {
		t.Fatal("typing should filter choices only")
	}
	click("Paper · b")
	if len(saved) != 1 || saved[0] != "custom:b" || current.Peek() != "custom:b" {
		t.Fatalf("wrong id %v", saved)
	}
	click(n.text("visual_theme"))
	view.Type("Gallery 31")
	view.Frame()
	view.Key(0, ui.KeyEnter)
	view.Advance(200 * time.Millisecond)
	if len(saved) != 2 || saved[1] != "custom:t-31" {
		t.Fatalf("keyboard did not reach final theme: %v", saved)
	}
	click(n.text("visual_theme"))
	view.Type("zzz")
	view.Frame()
	if !view.HasText(n.text("theme_no_match")) {
		t.Fatal("missing search feedback")
	}
	busy.Set(true)
	view.Frame()
	if view.HasText(n.text("theme_no_match")) || len(saved) != 2 || current.Peek() != "custom:t-31" {
		t.Fatal("busy picker changed the selection or remained open")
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
