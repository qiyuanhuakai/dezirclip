package main

import (
	"encoding/json"
	"maps"
	"testing"

	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-presets"
)

func TestNativePopupStyleOnlyFollowsTheActiveTheme(t *testing.T) {
	theme := protocol.DesktopThemePackage{
		Format: "dezirclip-theme", Version: 1, Id: "accent", Name: "Accent",
		Base: "macos", Css: ":root.theme-custom {--dc-accent:#395880}",
	}
	catalog := func() string {
		t.Helper()
		data, err := json.Marshal([]protocol.DesktopThemePackage{theme})
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	old := map[string]string{"app.theme": "macos"}
	next := maps.Clone(old)
	next["app.custom_themes"] = catalog()
	next["app.preview_opacity"] = "35"
	if nativePopupStyleChanged(old, next) {
		t.Fatal("an unused theme or a preview-only opacity change should leave quick paste alone")
	}
	old = maps.Clone(next)
	next["app.theme"] = "custom:accent"
	if !nativePopupStyleChanged(old, next) {
		t.Fatal("selecting a custom theme should update the popup")
	}
	old = maps.Clone(next)
	theme.Name = "Renamed"
	next["app.custom_themes"] = catalog()
	if nativePopupStyleChanged(old, next) {
		t.Fatal("renaming the active theme should leave its appearance alone")
	}
	theme.Css = ":root.theme-custom {--dc-accent:#aabfdf}"
	next["app.custom_themes"] = catalog()
	if !nativePopupStyleChanged(old, next) {
		t.Fatal("editing the active theme's CSS should update the popup")
	}
}

func TestNativePopupAppearanceUsesSelectedThemeAndSeparateOpacity(t *testing.T) {
	for _, name := range []string{"retro", "mica", "acrylic", "liquid-glass", "macos", "scifi"} {
		for _, mode := range []string{"light", "dark"} {
			t.Run(name+"/"+mode, func(t *testing.T) {
				settings := map[string]string{
					"app.theme": name, "app.color_mode": mode, "app.language": "en",
					"app.font_main": "Example UI", "app.clipboard_item_font_size": "18",
					"app.surface_opacity": "20", "app.preview_opacity": "0",
				}
				got := resolveNativeSurfaceAppearance(settings, mode == "light")
				preset := presets.Select(name, mode)
				want := preset.Tokens()
				tint := preset.SurfaceTint()
				if tint == "" {
					tint = want.Background
				}
				if got.frame.Kind != name || !got.quickPaste.Valid() || !got.preview.Valid() {
					t.Fatalf("invalid popup styles: %+v", got)
				}
				if got.quickPaste.Mode != mode || got.quickPaste.Tokens.Background != tint ||
					got.quickPaste.Tokens.Accent != want.Accent || got.preview.Tokens.Background != tint {
					t.Fatalf("popup palette disagrees with the selected preset: %+v", got)
				}
				if got.quickPaste.Tokens.FontFamilies[0] != "Example UI" || got.preview.Tokens.FontFamilies[0] != "Example UI" ||
					got.quickPaste.Tokens.FontSize != 18 || got.preview.Tokens.FontSize != 18 {
					t.Fatalf("popup typography settings were not applied: quick paste %+v, preview %+v",
						got.quickPaste.Tokens, got.preview.Tokens)
				}
				wantQuick := .20
				if name == "scifi" || name == "retro" || name == "macos" {
					// The shared V3 skin declares an opaque window. Preview still
					// has an independent, user-adjustable opacity.
					wantQuick = 1
				}
				if got.quickPaste.Opacity != wantQuick || got.preview.Opacity != 0 {
					t.Fatalf("independent opacity values were lost: quick paste %g, preview %g", got.quickPaste.Opacity, got.preview.Opacity)
				}
				delete(settings, "app.preview_opacity")
				for _, surface := range []string{"20", "96", "0"} {
					settings["app.surface_opacity"] = surface
					if preview := resolveNativeSurfaceAppearance(settings, false).preview.Opacity; preview != .65 {
						t.Fatalf("surface %s changed preview opacity to %v", surface, preview)
					}
				}
			})
		}
	}
}

func TestNativePopupAppearanceUpdatesImportedThemeOnSystemModeChange(t *testing.T) {
	custom := protocol.DesktopThemePackage{Format: "dezirclip-theme", Version: 1, Id: "hours", Name: "Hours", Base: "liquid-glass",
		Css: ":root.theme-custom {--dc-surface-window:#e6dccd;--dc-accent:#395880} :root.theme-custom.dark-mode {--dc-surface-window:#242838;--dc-accent:#aabfdf}"}
	catalog, err := json.Marshal([]protocol.DesktopThemePackage{custom})
	if err != nil {
		t.Fatal(err)
	}
	settings := map[string]string{
		"app.theme": "custom:hours", "app.custom_themes": string(catalog), "app.color_mode": "system", "app.language": "en",
	}
	light := resolveNativeSurfaceAppearance(settings, false)
	dark := resolveNativeSurfaceAppearance(settings, true)
	if light.frame.Kind != "liquid-glass" || light.quickPaste.Mode != "light" || light.quickPaste.Tokens.Accent != "#395880" ||
		dark.quickPaste.Mode != "dark" || dark.preview.Tokens.Background != "#242838" || dark.preview.Tokens.Accent != "#aabfdf" {
		t.Fatalf("imported appearance did not follow the system mode: light=%+v dark=%+v", light, dark)
	}
	if light.pickerKit != nil || dark.pickerKit != nil {
		t.Fatal("legacy CSS must retain the compatibility picker")
	}
}

func TestNativeQuickPasteOnlyScopesValidPortableThemes(t *testing.T) {
	raw, err := presets.ReadRecipe("macos")
	if err != nil {
		t.Fatal(err)
	}
	recipe := json.RawMessage(raw)
	entry := protocol.DesktopThemePackage{Format: "dezirclip-theme", Version: 2, Id: "paper", Name: "Paper", Base: "mica", Recipe: &recipe}
	settings := map[string]string{"app.theme": "custom:paper", "app.color_mode": "system"}
	setCatalog := func() {
		data, err := json.Marshal([]protocol.DesktopThemePackage{entry})
		if err != nil {
			t.Fatal(err)
		}
		settings["app.portable_themes"] = string(data)
	}
	setCatalog()
	for _, dark := range []bool{false, true} {
		if popup := resolveNativeSurfaceAppearance(settings, dark); popup.pickerKit == nil {
			t.Fatalf("portable recipe did not reach the picker for dark=%t", dark)
		}
	}
	recipe = json.RawMessage(`{}`)
	setCatalog()
	if popup := resolveNativeSurfaceAppearance(settings, false); popup.pickerKit != nil || popup.frame.Kind != "mica" {
		t.Fatalf("invalid recipe should keep the base picker: %+v", popup)
	}
}
