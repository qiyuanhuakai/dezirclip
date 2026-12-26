package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/internal/windowappearance"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/qiyuanhuakai/dezirclip/clients/go/client"
	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/internal/model"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/surfaces/quickpaste"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/controls"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/theme"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-presets"
)

type appearanceCache struct {
	Key        string
	Appearance theme.Appearance
}

var appearanceSettingKeys = [...]string{
	"app.theme", "app.theme_layout", "app.color_mode", "app.custom_themes", "app.portable_themes", "app.native_themes", protocol.SettingFontMain,
	"app.clipboard_item_font_size", "app.surface_opacity", "app.language",
}

func appearanceKey(settings map[string]string) string {
	var values [len(appearanceSettingKeys)]string
	for i, key := range appearanceSettingKeys {
		values[i] = settings[key]
		if key == "app.language" {
			values[i] = string(mainLanguage(values[i]))
		}
	}
	encoded, _ := json.Marshal(values)
	return string(encoded)
}

func nativeAppearancePath(owner *client.Client) string {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	profile, err := (&Library{owner}).ProfileInfo(ctx)
	if err != nil || !filepath.IsAbs(profile.DataDirectory) {
		return ""
	}
	return filepath.Join(profile.DataDirectory, "mygo-native-appearance.json")
}

func nativeInterfaceFont(settings map[string]string) string {
	font := strings.TrimSpace(settings[protocol.SettingFontMain])
	if len(font) > 256 {
		return ""
	}
	return font
}

func opacityPreference(value string) int {
	number, err := strconv.ParseFloat(strings.TrimSpace(value), 64)
	if err == nil && !math.IsNaN(number) && !math.IsInf(number, 0) {
		return int(math.Round(max(0, min(100, number))))
	}
	return 65
}

// Without a compositor backdrop the raw tint can leave text from another
// window legible under the history. Keep both slider endpoints, matching
// the two slopes in wayland-material.css. Never change the saved percent.
func waylandMaterialAlpha(theme string, percent int) float32 {
	x := float32(min(100, max(0, percent))) / 100
	var neutral float32
	switch theme {
	case "mica":
		neutral = .94
	case "acrylic":
		neutral = .87
	default:
		return x
	}
	return min(x*neutral/.65, 1-(1-x)*(1-neutral)/.35)
}

type nativeSurfaceAppearance struct {
	custom       bool
	frame        windowappearance.Frame
	quickPaste   theme.Appearance
	pickerKit    *controls.Kit
	viewer       *theme.ViewerAppearance
	recipeDigest [sha256.Size]byte
	preview      theme.Appearance
	preset       presets.Preset
}

func windowFillHex(w theme.WidgetStyle) string {
	return fmt.Sprintf("#%02x%02x%02x", w.Fill[0], w.Fill[1], w.Fill[2])
}

func surfaceThemeSelection(settings map[string]string) (string, *protocol.DesktopThemePackage) {
	base := settings["app.theme"]
	if entry := bundledSkins()[base]; entry != nil {
		return entry.Base, entry
	}
	if strings.HasPrefix(base, "custom:") {
		if imported := selectedImportedTheme(importedThemeCatalog(settings["app.custom_themes"], settings["app.portable_themes"], settings["app.native_themes"]), base); imported != nil {
			return imported.Base, imported
		}
		base = ""
	}
	if base == "" {
		base = model.DefaultBuiltinTheme
	}
	return base, nil
}

func resolveNativeSurfaceAppearance(settings map[string]string, systemDark bool) nativeSurfaceAppearance {
	mode := settings["app.color_mode"]
	if mode != "light" && mode != "dark" {
		mode = "light"
		if systemDark {
			mode = "dark"
		}
	}
	base, imported := surfaceThemeSelection(settings)
	preset := presets.Select(base, mode)
	var pickerKit *controls.Kit
	var recipeDigest [sha256.Size]byte
	font := nativeInterfaceFont(settings)
	var window *theme.WidgetStyle
	active, err := compileDesktopTheme(imported)
	if err != nil {
		base, imported = model.DefaultBuiltinTheme, nil
		preset = presets.Select(base, mode)
	}
	frame := windowappearance.Frame{Kind: base}
	if active != nil {
		preset = active.light
		if mode == "dark" {
			preset = active.dark
		}
		if active.recipe != nil {
			kit, _ := active.recipe.Kit(mode)
			kit = kit.WithInterfaceFont(font)
			pickerKit = &kit
			digest := sha256.New()
			digest.Write(*imported.Recipe)
			if active.skin != nil {
				digest.Write(*imported.Native)
				frame = active.frame(mode)
				style, _ := active.skin.Window(mode, active.skin.UsesWindowTint(mode) || windowappearance.Available(frame.Kind))
				window = &style
			}
			digest.Sum(recipeDigest[:0])
		}
	}
	a := theme.Appearance{
		Mode: mode, Locale: string(mainLanguage(settings["app.language"])), Tokens: preset.Tokens(),
		Opacity: float64(opacityPreference(settings["app.surface_opacity"])) / 100,
	}
	if font != "" {
		a.Tokens.FontFamilies = []string{font}
	}
	if tint := preset.SurfaceTint(); tint != "" {
		a.Tokens.Background = tint
	}
	if window != nil {
		a.Tokens.Background = windowFillHex(*window)
		if frame.Kind == windowappearance.Blur {
			a.Tokens.Radius = int(window.Radius)
		}
		if !active.skin.UsesWindowTint(mode) && !windowappearance.Available(frame.Kind) {
			a.Opacity = 1
		}
	}
	a.Tokens.FontSize = nativeItemSize.value(settings)
	preview := a
	preview.Opacity = float64(opacityPreference(settings["app.preview_opacity"])) / 100
	return nativeSurfaceAppearance{frame: frame, custom: active.usesCustomTint(mode), viewer: active.viewerPaint(mode), quickPaste: a, pickerKit: pickerKit, recipeDigest: recipeDigest, preview: preview, preset: preset}
}

func nativePopupStyleChanged(previous, current map[string]string) bool {
	if slices.ContainsFunc(appearanceSettingKeys[:], func(key string) bool {
		return key != "app.theme" && key != "app.custom_themes" && key != "app.portable_themes" && key != "app.native_themes" && previous[key] != current[key]
	}) {
		return true
	}
	if previous["app.theme"] == current["app.theme"] && previous["app.custom_themes"] == current["app.custom_themes"] &&
		previous["app.portable_themes"] == current["app.portable_themes"] && previous["app.native_themes"] == current["app.native_themes"] {
		return false
	}
	oldBase, oldTheme := surfaceThemeSelection(previous)
	newBase, newTheme := surfaceThemeSelection(current)
	if oldBase != newBase || (oldTheme == nil) != (newTheme == nil) {
		return true
	}
	return oldTheme != nil && !sameThemePaint(oldTheme, newTheme)
}

func bindResidentAppearance(ctx context.Context, owner *client.Client, panel *quickpaste.Panel, startup map[string]string, native bool, previewChanged func(nativeSurfaceAppearance), settingsChanged func(map[string]string)) func() {
	var latest map[string]string
	var previousSystemDark bool
	applied := false
	apply := func(settings map[string]string) {
		if !native {
			restoreWebViewAppearance(owner, panel, settings)
			return
		}
		previous := latest
		latest = settings
		systemDark := settings["app.color_mode"] != "light" && settings["app.color_mode"] != "dark" && mygo.Theme.IsDark()
		popupChanged := !applied || previousSystemDark != systemDark || nativePopupStyleChanged(previous, settings)
		opacityChanged := opacityPreference(settings["app.preview_opacity"]) !=
			opacityPreference(previous["app.preview_opacity"])
		if !popupChanged && !opacityChanged {
			return
		}
		applied, previousSystemDark = true, systemDark
		resolved := resolveNativeSurfaceAppearance(settings, systemDark)
		if popupChanged {
			panel.SetAppearance(resolved.quickPaste, resolved.preset.Picker(), nativeInterfaceFont(settings), resolved.pickerKit, resolved.frame)
		}
		previewChanged(resolved)
	}
	apply(startup)
	settingsChanged(startup)
	if native {
		unsubscribe := mygo.Theme.OnUpdated(func() { apply(latest) })
		mygo.App.OnWillQuit(func(*mygo.QuitEvent) { unsubscribe() })
	}

	reading, refreshPending := false, false
	var refresh func()
	refresh = func() {
		if ctx.Err() != nil {
			return
		}
		if reading {
			refreshPending = true
			return
		}
		reading = true
		go func() {
			read, cancel := context.WithTimeout(ctx, 2*time.Second)
			defer cancel()
			values, err := (&Library{owner}).reader().CurrentPreferenceValues(read)
			mygo.RunOnMain(func() {
				reading = false
				if ctx.Err() != nil {
					return
				}
				if refreshPending {
					refreshPending = false
					refresh()
				} else if err == nil {
					apply(values)
					settingsChanged(values)
				}
			})
		}()
	}
	panel.SetAppearanceRefresher(refresh)
	if native {
		return refresh
	}
	return nil
}

func restoreWebViewAppearance(owner *client.Client, panel *quickpaste.Panel, settings map[string]string) {
	mode := settings["app.color_mode"]
	if mode != "light" && mode != "dark" {
		mode = (&DesktopShell{}).SystemThemeMode(context.Background())
	}
	if mode != "dark" {
		mode = "light"
	}
	resolved := resolveNativeSurfaceAppearance(settings, mode == "dark")
	a := resolved.quickPaste
	path := nativeAppearancePath(owner)
	if info, err := os.Lstat(path); err == nil && info.Mode().IsRegular() && info.Size() <= 65536 {
		if bytes, err := os.ReadFile(path); err == nil {
			var cached appearanceCache
			if json.Unmarshal(bytes, &cached) == nil && cached.Key == appearanceKey(settings) && cached.Appearance.Mode == a.Mode && cached.Appearance.Valid() {
				a = cached.Appearance
			}
		}
	}
	a.Tokens.Background = resolved.quickPaste.Tokens.Background
	panel.SetAppearance(a, resolved.preset.Picker(), nativeInterfaceFont(settings), nil, resolved.frame)
	refreshPinnedAppearance(owner, resolved)
}

func saveNativeAppearance(owner *client.Client, panel *quickpaste.Panel, appearance theme.Appearance) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	settings, err := (&Library{owner}).reader().CurrentPreferenceValues(ctx)
	if err != nil {
		return
	}
	resolved := resolveNativeSurfaceAppearance(settings, appearance.Mode == "dark")
	if appearance.Mode != resolved.quickPaste.Mode {
		return
	}
	appearance.Locale = resolved.quickPaste.Locale
	appearance.Tokens.Background = resolved.quickPaste.Tokens.Background
	panel.SetAppearance(appearance, resolved.preset.Picker(), nativeInterfaceFont(settings), nil, resolved.frame)
	refreshPinnedAppearance(owner, resolved)
	path := nativeAppearancePath(owner)
	if path == "" {
		return
	}
	bytes, err := json.Marshal(appearanceCache{appearanceKey(settings), appearance})
	if err != nil || len(bytes) > 65536 {
		return
	}
	file, err := os.CreateTemp(filepath.Dir(path), ".native-appearance-")
	if err != nil {
		return
	}
	defer os.Remove(file.Name())
	_, err = file.Write(bytes)
	closed := file.Close()
	if err == nil && closed == nil {
		_ = os.Rename(file.Name(), path)
	}
}
