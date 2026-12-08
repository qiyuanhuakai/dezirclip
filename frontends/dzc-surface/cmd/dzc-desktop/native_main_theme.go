package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/controls"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-presets"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-presets/recipes"
)

const maxImportedThemes = 32

type nativeTheme struct {
	base        string
	light, dark presets.Preset
	recipe      *controls.CompiledTheme
}

func (n *nativeMain) configureThemes(selection, legacy, portable string) {
	previous := n.findImportedTheme(n.theme)
	if legacy != n.preferences["app.custom_themes"] || portable != n.preferences["app.portable_themes"] {
		n.importedThemes = importedThemeCatalog(legacy, portable)
	} else if selection == n.theme {
		return
	}
	entry := n.findImportedTheme(selection)
	if entry == nil {
		n.importedTheme = nil
		return
	}
	if n.importedTheme != nil && previous != nil && previous.Base == entry.Base && sameThemePaint(previous, entry) {
		return
	}
	n.importedTheme = &nativeTheme{
		base: entry.Base, light: importedPreset(entry, "light"), dark: importedPreset(entry, "dark"),
	}
	if entry.Version == 2 {
		compiled, err := readPortableTheme(*entry)
		if err != nil {
			n.importedTheme = nil
			return
		}
		n.importedTheme.recipe = &compiled
	}
}

func importedThemeCatalog(legacy, portable string) []protocol.DesktopThemePackage {
	var imported []protocol.DesktopThemePackage
	seen := make(map[string]bool)
	for i, catalog := range []string{legacy, portable} {
		if catalog == "" {
			continue
		}
		var entries []protocol.DesktopThemePackage
		if json.Unmarshal([]byte(catalog), &entries) != nil || len(entries)+len(imported) > maxImportedThemes {
			return nil
		}
		for _, entry := range entries {
			if entry.Format == "dezirclip-theme" && entry.Version == uint32(i+1) &&
				(entry.Version == 1 || entry.Recipe != nil) && entry.Id != "" && entry.Name != "" && !seen[entry.Id] {
				seen[entry.Id] = true
				imported = append(imported, entry)
			}
		}
	}
	return imported
}

func (n *nativeMain) findImportedTheme(selection string) *protocol.DesktopThemePackage {
	return selectedImportedTheme(n.importedThemes, selection)
}

func selectedImportedTheme(catalog []protocol.DesktopThemePackage, selection string) *protocol.DesktopThemePackage {
	id, isCustom := strings.CutPrefix(selection, "custom:")
	if !isCustom {
		return nil
	}
	for i := range catalog {
		if catalog[i].Id == id {
			return &catalog[i]
		}
	}
	return nil
}

func (n *nativeMain) themeBase() string {
	if n.importedTheme != nil {
		return n.importedTheme.base
	}
	if n.theme == "" || strings.HasPrefix(n.theme, "custom:") {
		return "mica"
	}
	return n.theme
}

type nativeBuiltinRecipe struct {
	id    string
	theme controls.CompiledTheme
}

func (n *nativeMain) builtinRecipeKit() (controls.Kit, bool) {
	mode := "light"
	if n.mode == "dark" {
		mode = "dark"
	}
	if n.importedTheme != nil {
		if n.importedTheme.recipe == nil {
			return controls.Kit{}, false
		}
		kit, err := n.importedTheme.recipe.Kit(mode)
		return kit, err == nil
	}
	id := n.themeBase()
	if n.builtinRecipe.id != id {
		n.builtinRecipe = nativeBuiltinRecipe{id: id}
		if raw, err := recipes.Read(id); err == nil {
			n.builtinRecipe.theme, _ = controls.ReadCompiledTheme(bytes.NewReader(raw))
		}
	}
	kit, err := n.builtinRecipe.theme.Kit(mode)
	return kit, err == nil
}

func (n *nativeMain) portableDialogKit() *controls.Kit {
	if n.importedTheme == nil || n.importedTheme.recipe == nil {
		return nil
	}
	kit, ok := n.builtinRecipeKit()
	if !ok {
		return nil
	}
	kit = kit.WithInterfaceFont(nativeInterfaceFont(n.preferences)).
		WithMonospaceFont(n.preferences[protocol.SettingFontMono]).
		WithSurfaceOpacity(n.currentSurfaceOpacity())
	return &kit
}

func (n *nativeMain) mainMonospaceFont() string {
	if font := strings.TrimSpace(n.preferences[protocol.SettingFontMono]); font != "" {
		return font
	}
	if kit, ok := n.builtinRecipeKit(); ok {
		return kit.MonospaceFont()
	}
	return ""
}

func (n *nativeMain) preset() presets.Preset {
	if n.importedTheme != nil {
		if n.mode == "dark" {
			return n.importedTheme.dark
		}
		return n.importedTheme.light
	}
	return presets.Select(n.themeBase(), n.mode)
}

func readPortableTheme(entry protocol.DesktopThemePackage) (controls.CompiledTheme, error) {
	if entry.Recipe == nil {
		return controls.CompiledTheme{}, fmt.Errorf("theme %q has no portable recipe", entry.Id)
	}
	return controls.ReadCompiledTheme(bytes.NewReader(*entry.Recipe))
}

func sameThemePaint(old, next *protocol.DesktopThemePackage) bool {
	if old.Version != next.Version || old.Css != next.Css || (old.Recipe == nil) != (next.Recipe == nil) {
		return false
	}
	return old.Recipe == nil || bytes.Equal(*old.Recipe, *next.Recipe)
}

// Project validated portable colors into the shell's compatibility preset.
// Scoped controls continue to consume the complete recipe through controls.Kit.
func importedPreset(entry *protocol.DesktopThemePackage, mode string) presets.Preset {
	if entry.Version == 1 {
		return presets.Imported(entry.Base, mode, entry.Css)
	}
	if _, err := readPortableTheme(*entry); err != nil {
		return presets.Select(entry.Base, mode)
	}
	var document struct {
		Modes map[string]struct {
			Tokens struct {
				Background, Surface, Popup, Text, Muted, Accent, OnAccent, Selected, Border string
				Radius                                                                      float64
			}
		}
	}
	if err := json.Unmarshal(*entry.Recipe, &document); err != nil {
		return presets.Select(entry.Base, mode)
	}
	tokens := document.Modes[mode].Tokens
	source := fmt.Sprintf(`:root {--dc-surface-window:%s;--dc-surface-input:%s;--dc-surface-raised:%s;
--dc-text-primary:%s;--dc-text-secondary:%s;--dc-accent:%s;--dc-text-on-accent:%s;
--dc-accent-soft:%s;--dc-border:%s;--dc-radius:%gpx}`,
		tokens.Background, tokens.Surface, tokens.Popup, tokens.Text, tokens.Muted, tokens.Accent, tokens.OnAccent,
		tokens.Selected, tokens.Border, tokens.Radius)
	return presets.Imported(entry.Base, mode, source)
}
