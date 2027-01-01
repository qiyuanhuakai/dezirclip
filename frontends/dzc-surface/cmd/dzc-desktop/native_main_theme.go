package main

import (
	"bytes"
	"fmt"
	"github.com/MoeForge/moego/json"
	"log"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/skinlayout"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/internal/model"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/internal/windowappearance"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/controls"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/desktop"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/paint"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/theme"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-presets"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-presets/recipes"
	nativerecipes "github.com/qiyuanhuakai/deziro-ui/packages/ui-presets/recipes/native"
)

const maxImportedThemes = 32

type nativeTheme struct {
	asleep                atomic.Bool
	layout                *skinlayout.Layout
	ruled                 bool
	cardFont              string
	base                  string
	light, dark           presets.Preset
	recipe                *controls.CompiledTheme
	skin                  *desktop.Skin
	lightFrame, darkFrame windowappearance.Frame
}

// Bundled and user-provided native packages use exactly the same compiler.
// Keep their namespaces distinct so a user can edit a bundled copy.
var bundledSkins = sync.OnceValue(func() map[string]*protocol.DesktopThemePackage {
	result := make(map[string]*protocol.DesktopThemePackage)
	for _, choice := range model.BuiltinThemes() {
		raw := model.NativeBuiltinPackage(choice.ID)
		if raw == "" {
			continue
		}
		var entry protocol.DesktopThemePackage
		if json.Unmarshal([]byte(raw), &entry) == nil && entry.Version == 3 && entry.Id == choice.ID {
			result[choice.ID] = &entry
		}
	}
	return result
})

func resolveThemePackage(catalog []protocol.DesktopThemePackage, selection string) *protocol.DesktopThemePackage {
	if builtin := bundledSkins()[selection]; builtin != nil {
		return builtin
	}
	return selectedImportedTheme(catalog, selection)
}

func compileDesktopTheme(entry *protocol.DesktopThemePackage) (*nativeTheme, error) {
	opts, err := installedThemeOptions(entry)
	if err != nil {
		return nil, err
	}
	return compileDesktopThemeWithOptions(entry, opts)
}

func compileDesktopThemeWithOptions(entry *protocol.DesktopThemePackage, opts paint.Options) (*nativeTheme, error) {
	if entry == nil {
		return nil, nil
	}
	if entry.Version == 1 {
		return &nativeTheme{base: entry.Base, light: importedPreset(entry, "light"), dark: importedPreset(entry, "dark")}, nil
	}
	compiled, err := readPortableTheme(*entry)
	if err != nil {
		return nil, err
	}
	layout, err := skinlayout.Read(entry.Layout)
	if err != nil {
		return nil, err
	}
	t := &nativeTheme{base: entry.Base, recipe: &compiled, layout: layout}
	if entry.Version == 3 {
		if entry.Native == nil {
			return nil, fmt.Errorf("theme %q has no native skin", entry.Id)
		}
		hostActive := opts.Active
		opts.Active = func() bool { return !t.asleep.Load() && (hostActive == nil || hostActive()) }
		skin, err := nativerecipes.CompileSkin(compiled, *entry.Native, opts)
		if err != nil {
			return nil, err
		}
		t.skin = &skin
		// The compiled skin paints generic widgets. Product layouts can
		// also reserve space for a ruled card's leading and footer slots.
		if layout != nil {
			var spec struct {
				Controls   struct{ Cards string }
				Typography struct{ Card struct{ Families []string } }
			}
			if err := json.Unmarshal(*entry.Native, &spec); err != nil {
				return nil, err
			}
			t.ruled = spec.Controls.Cards == "ruled"
			// The skin applies this explicit family list after resolving host
			// defaults. Preserve that precedence when adapting the line limit.
			t.cardFont = strings.Join(spec.Typography.Card.Families, ", ")
		}
		if skin.Material() == "opaque" {
			k, _ := skin.Kit("light")
			if original, _ := k.DesktopPreset(); original != "" {
				t.base = original
			}
		}
		t.light, err = presets.FromSkin(skin, "light")
		if err != nil {
			return nil, err
		}
		t.dark, err = presets.FromSkin(skin, "dark")
		if err != nil {
			return nil, err
		}
		t.lightFrame = windowappearance.Resolve(t.base, "light", t.skin)
		t.darkFrame = windowappearance.Resolve(t.base, "dark", t.skin)
		return t, nil
	} else if entry.Version != 2 || entry.Native != nil {
		return nil, fmt.Errorf("unsupported theme version for %q", entry.Id)
	}
	light, _ := compiled.Kit("light")
	dark, _ := compiled.Kit("dark")
	t.light, t.dark = presets.Portable(entry.Base, "light", light), presets.Portable(entry.Base, "dark", dark)
	return t, nil
}

func (n *nativeMain) configureThemes(selection, legacy, portable string, native ...string) {
	previous := resolveThemePackage(n.importedThemes, n.theme)
	raw := ""
	if len(native) > 0 {
		raw = native[0]
	}
	if legacy != n.preferences["app.custom_themes"] || portable != n.preferences["app.portable_themes"] || raw != n.preferences["app.native_themes"] {
		n.importedThemes = importedThemeCatalog(legacy, portable, raw)
	} else if selection == n.theme && n.importedTheme != nil {
		return
	}
	entry := resolveThemePackage(n.importedThemes, selection)
	if n.importedTheme != nil && previous != nil && entry != nil && previous.Base == entry.Base && sameThemePaint(previous, entry) {
		return
	}
	if staged := n.activating; staged != nil && staged.entry != nil && entry != nil && staged.entry.Id == entry.Id && staged.entry.Base == entry.Base && sameThemePaint(staged.entry, entry) {
		staged.publish()
		n.importedTheme = staged.active
		return
	}
	active, err := compileDesktopTheme(entry)
	if err != nil {
		log.Printf("Native theme unavailable, using the default preset: %v", err)
	}
	n.importedTheme = active
}

func importedThemeCatalog(catalogs ...string) []protocol.DesktopThemePackage {
	var imported []protocol.DesktopThemePackage
	seen := make(map[string]bool)
	for i, catalog := range catalogs {
		if catalog == "" {
			continue
		}
		var entries []protocol.DesktopThemePackage
		if json.Unmarshal([]byte(catalog), &entries) != nil || len(entries)+len(imported) > maxImportedThemes {
			return nil
		}
		for _, entry := range entries {
			if entry.Format == "dezirclip-theme" && entry.Version == uint32(i+1) &&
				(entry.Version == 1 || entry.Recipe != nil) && (entry.Version == 3) == (entry.Native != nil) && entry.Id != "" && entry.Name != "" && !seen[entry.Id] {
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
	if n.theme == "" || n.themeUnavailable() {
		return model.DefaultBuiltinTheme
	}
	return n.theme
}

func (t *nativeTheme) frame(mode string) windowappearance.Frame {
	if t.skin == nil {
		return windowappearance.Frame{Kind: t.base}
	}
	if mode == "dark" {
		return t.darkFrame
	}
	return t.lightFrame
}

func (n *nativeMain) windowFrame() windowappearance.Frame {
	if t := n.importedTheme; t != nil {
		frame := t.frame(n.mode)
		if shape := n.layoutShape(); shape != nil {
			if shape.Kind == "path" {
				return frame.Contour()
			}
			frame.Radius = shape.Radius
		}
		opacity := n.currentSurfaceOpacity()
		desktop := n.authorizedBackground() == nil
		if desktop && n.desktopGlass() {
			opacity = desktopGlassLayers(opacity).blur
		}
		return frame.WithGlassOpacity(opacity).WithRefraction(n.preferences[protocol.SettingGlassRefraction] == "true" && opacity > 0 && desktop)
	}
	return windowappearance.Frame{Kind: n.themeBase()}.WithGlassOpacity(n.currentSurfaceOpacity())
}

func (n *nativeMain) themeUnavailable() bool {
	return n.importedTheme == nil && strings.HasPrefix(n.theme, "custom:")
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

// V2 provides a scoped kit only. V3 owns the complete desktop patterns,
// including the user's chosen control set, density and decoration.
func (n *nativeMain) portableOnlyKit() *controls.Kit {
	if n.importedTheme == nil || n.importedTheme.skin != nil {
		return nil
	}
	return n.portableThemeKit()
}
func (t *nativeTheme) viewerPaint(mode string) *theme.ViewerAppearance {
	if t == nil || t.skin == nil {
		return nil
	}
	a, err := t.skin.Appearance(mode)
	if err != nil {
		return nil
	}
	v := a.Viewer()
	return &v
}
func (t *nativeTheme) usesCustomTint(mode string) bool {
	return t != nil && (t.skin == nil || !t.skin.UsesWindowTint(mode))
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
	if (old.Layout == nil) != (next.Layout == nil) || old.Layout != nil && !bytes.Equal(*old.Layout, *next.Layout) {
		return false
	}
	if (old.Bundle == nil) != (next.Bundle == nil) || old.Bundle != nil && !bytes.Equal(*old.Bundle, *next.Bundle) {
		return false
	}
	if old.Version != next.Version || old.Css != next.Css || (old.Recipe == nil) != (next.Recipe == nil) {
		return false
	}
	if (old.Native == nil) != (next.Native == nil) || old.Native != nil && !bytes.Equal(*old.Native, *next.Native) {
		return false
	}
	return old.Recipe == nil || bytes.Equal(*old.Recipe, *next.Recipe)
}

// The legacy adapter parses a stylesheet once for both modes, including
// when a preview or another pane requests it again. Bound retention to
// one source. No active UI state or asset handles are stored here.
var legacyPalette struct {
	sync.Mutex
	base, css   string
	light, dark presets.Preset
}

// Only V1 stores user CSS. V2 and V3 share the validated portable palette.
func importedPreset(entry *protocol.DesktopThemePackage, mode string) presets.Preset {
	if entry.Version == 1 {
		legacyPalette.Lock()
		defer legacyPalette.Unlock()
		if entry.Base != legacyPalette.base || entry.Css != legacyPalette.css {
			legacyPalette.light = presets.Imported(entry.Base, "light", entry.Css)
			legacyPalette.dark = presets.Imported(entry.Base, "dark", entry.Css)
			legacyPalette.base, legacyPalette.css = entry.Base, entry.Css
		}
		if mode == "dark" {
			return legacyPalette.dark
		}
		return legacyPalette.light
	}
	if compiled, err := readPortableTheme(*entry); err == nil {
		if kit, err := compiled.Kit(mode); err == nil {
			return presets.Portable(entry.Base, mode, kit)
		}
	}
	return presets.Select(entry.Base, mode)
}
