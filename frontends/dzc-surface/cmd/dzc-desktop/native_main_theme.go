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
	if entry.Version == 2 {
		compiled, err := readPortableTheme(*entry)
		if err != nil {
			n.importedTheme = nil
			return
		}
		light, _ := compiled.Kit("light")
		dark, _ := compiled.Kit("dark")
		n.importedTheme = &nativeTheme{base: entry.Base, recipe: &compiled,
			light: presets.Portable(entry.Base, "light", light), dark: presets.Portable(entry.Base, "dark", dark)}
		return
	}
	n.importedTheme = &nativeTheme{base: entry.Base, light: importedPreset(entry, "light"), dark: importedPreset(entry, "dark")}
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

func (n *nativeMain) portableThemeKit() *controls.Kit {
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

// Only v1 stores user CSS. V2 always projects a validated recipe directly.
func importedPreset(entry *protocol.DesktopThemePackage, mode string) presets.Preset {
	if entry.Version == 1 {
		return presets.Imported(entry.Base, mode, entry.Css)
	}
	if compiled, err := readPortableTheme(*entry); err == nil {
		if kit, err := compiled.Kit(mode); err == nil {
			return presets.Portable(entry.Base, mode, kit)
		}
	}
	return presets.Select(entry.Base, mode)
}
