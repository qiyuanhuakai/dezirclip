package main

import (
	"context"
	"runtime"
	"strconv"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/controls"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/patterns"
)

type nativeFontChoices struct {
	main, mono []string
}

type nativeRangeSetting struct {
	key, unit                  string
	minimum, maximum, fallback int
}

var (
	nativeItemSize           = nativeRangeSetting{"app.clipboard_item_font_size", " px", 11, 18, 13}
	nativeTagSize            = nativeRangeSetting{"app.clipboard_tag_font_size", " px", 8, 14, 10}
	nativeSurfaceOpacity     = nativeRangeSetting{key: "app.surface_opacity", unit: "%", maximum: 100}
	nativePreviewOpacity     = nativeRangeSetting{key: "app.preview_opacity", unit: "%", maximum: 100}
	nativeContextMenuOpacity = nativeRangeSetting{key: "app.context_menu_opacity", unit: "%", maximum: 100, fallback: 96}
)

func (s nativeRangeSetting) value(preferences map[string]string) int {
	value, err := strconv.Atoi(preferences[s.key])
	if err != nil || value < s.minimum || value > s.maximum {
		return s.fallback
	}
	return value
}

func (n *nativeMain) typographySettings(c *ui.Context) {
	n.rangeSetting(c, nativeItemSize, n.text("clipboard_item_font_size", "Item font size"), n.text("clipboard_item_font_size_hint"), nativeItemSize.value(n.preferences))
	n.rangeSetting(c, nativeTagSize, n.text("clipboard_tag_font_size", "Tag font size"), n.text("clipboard_tag_font_size_hint"), nativeTagSize.value(n.preferences))

	if n.fontChoices == nil && !n.fontsFailed {
		n.findFonts()
	}
	type fontCatalog struct {
		options *nativeFontChoices
		failed  bool
	}
	catalog := nativeSettingsValue(n, func() fontCatalog { return fontCatalog{n.fontChoices, n.fontsFailed} })
	ui.DynamicOn(catalog.Get, func(current fontCatalog) {
		var fonts nativeFontChoices
		switch {
		case current.options != nil:
			fonts = *current.options
		case current.failed:
			ui.Row().Key("font-load-error").Style(s.ColumnSpan(-1), s.Gap(8), s.Wrap(true), nativeSettingReveal).Children(func() {
				ui.Text(n.text("common_error")).Style(s.TextColor(s.Palette.TextMuted))
				n.mainInputs().Button(c, controls.CommandOptions{Label: n.text("common_retry")}).OnClick(n.viewAction(n.findFonts))
			})
		default:
			ui.Text(n.text("native_loading_fonts")).Key("font-load-status").
				Style(s.TextColor(s.Palette.TextMuted), s.ColumnSpan(-1), nativeSettingReveal)
		}
		n.fontSetting(c, protocol.SettingFontMain, n.text(protocol.SettingFontMainLabel, "Interface font"),
			n.text("font_main_hint"), protocol.SettingFontMainSeedDefault, fonts.main)
		n.fontSetting(c, protocol.SettingFontMono, n.text(protocol.SettingFontMonoLabel, "Monospace font"),
			n.text("font_mono_hint"), protocol.SettingFontMonoSeedDefault, fonts.mono)
	})
}

func (n *nativeMain) availableFonts(ctx context.Context) ([]protocol.DesktopFont, error) {
	if runtime.GOOS != "darwin" {
		return n.library.SystemFonts(ctx)
	}
	// Use Core Text's exact renderer family names. AppKit also has fonts
	// that don't have a standalone font file the Host could enumerate.
	families := ui.FontFamilies()
	fonts := make([]protocol.DesktopFont, 0, len(families))
	for _, f := range families {
		if f.Name != "" {
			fonts = append(fonts, protocol.DesktopFont{Family: f.Name, IsMono: f.Monospaced})
		}
	}
	return fonts, ctx.Err()
}

func (n *nativeMain) findFonts() {
	window := n.window
	if window == nil || n.library == nil || n.readingFonts {
		return
	}
	n.readingFonts, n.fontsFailed = true, false
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
		defer cancel()
		fonts, err := n.availableFonts(ctx)
		var choices nativeFontChoices
		for _, font := range fonts {
			if font.IsMono {
				choices.mono = append(choices.mono, font.Family)
			} else {
				choices.main = append(choices.main, font.Family)
			}
		}
		// The available families belong to the renderer, independent of the clipboard session.
		window.Update(func() {
			if window.IsDestroyed() || n.window != window {
				return
			}
			n.readingFonts, n.fontsFailed = false, err != nil
			if err == nil {
				n.fontChoices = &choices
			}
			if n.settingsPaneVisible("appearance") {
				n.syncNativeView()
			}
		})
	}()
}

func (n *nativeMain) fontSetting(c *ui.Context, key, label, hint, fallback string, choices []string) {
	kit := n.mainInputs()
	system := n.text("font_default_option")
	options := make([]patterns.SelectOption, 1, len(choices)+2)
	options[0] = patterns.SelectOption{Label: system}
	selected := nativeSettingsValue(n, func() string { return n.displayedSetting(key, fallback) })
	unavailable := nativeSettingsValue(n, func() bool { return n.preferenceUnavailable(key) })
	value := selected.Peek()
	found := value == ""
	for _, family := range choices {
		options = append(options, patterns.SelectOption{Value: family, Label: family, FontFamily: family})
		found = found || family == value
	}
	if !found {
		options = append(options, patterns.SelectOption{Value: value, Label: value, FontFamily: value})
	}
	n.settingsForm().Row(c, patterns.FormRowOptions{Stacked: true}).Key(key).Children(func() {
		n.settingsForm().FieldLabel(c, label, n.settingsHelpLabel(label), hint)
		kit.SearchSelect(c, patterns.SearchSelectOptions{
			Label: label, Placeholder: system, NoMatches: n.text("no_matching_fonts"),
			Value: selected, Choices: options, DisabledWhen: unavailable.Get,
			OnChange: func(value string) { n.viewAction(func() { n.saveFont(key, value) })() },
		})
	})
}

func (n *nativeMain) saveFont(key, selected string) {
	n.saveSetting(key, selected)
}

func (n *nativeMain) rangeSetting(c *ui.Context, setting nativeRangeSetting, label, hint string, saved int) int {
	kit := n.mainInputs()
	row := n.settingsForm().Row(c, patterns.FormRowOptions{Stacked: true, Last: setting == nativeBackgroundOpacity}).Style(s.Gap(0)).Key(setting.key)
	switch setting.key {
	case "app.sound_volume", nativeBackgroundOpacity.key, nativeSurfaceOpacity.key:
		row.Style(nativeSettingReveal)
	}
	current := nativeSettingsValue(n, func() int {
		if setting == nativePreviewOpacity {
			return opacityPreference(n.preferences[setting.key])
		}
		if setting == nativeContextMenuOpacity {
			return setting.value(n.preferences)
		}
		if value, err := strconv.Atoi(n.preferences[setting.key]); err == nil && setting.minimum <= value && value <= setting.maximum {
			return value
		}
		return saved
	})
	disabled := nativeSettingsValue(n, func() bool { return n.preferenceBusy(setting.key) })
	draft := ui.NewSignal(float64(current.Peek()))
	dragging, edited := false, false
	ui.Watch(current.Get, func(value, _ int) {
		if !dragging && !edited && !n.preferenceController.Pending(setting.key) {
			draft.Set(float64(value))
		}
	})
	draftPointer := func() **int {
		switch setting {
		case nativeSurfaceOpacity:
			return &n.surfaceOpacityDraft
		case nativeBackgroundOpacity:
			return &n.background.opacityDraft
		default:
			return nil
		}
	}
	commit := func() {
		if !edited || dragging || disabled.Peek() {
			return
		}
		edited = false
		value := int(draft.Peek())
		previous := current.Peek()
		if value == previous {
			return
		}
		opacity := draftPointer()
		if n.preferenceUnavailable(setting.key) {
			if opacity != nil {
				*opacity = nil
			}
			draft.Set(float64(previous))
			return
		}
		serialized := strconv.Itoa(value)
		n.savePreference(setting.key, serialized, 4*time.Second, func(ctx context.Context, epoch uint64) error {
			return n.library.SetSetting(ctx, setting.key, serialized, epoch)
		}, func(err error) {
			if opacity != nil {
				*opacity = nil
			}
			if err != nil {
				draft.Set(float64(current.Peek()))
			}
		})
	}
	row.Children(func() {
		ui.Row().Style(s.Width(s.Percent(100)), s.Gap(8), s.Align(s.Center)).Children(func() {
			n.settingsForm().FieldLabel(c, label, n.settingsHelpLabel(label), hint).Style(s.Grow(1))
			ui.Text(func() string { return strconv.Itoa(int(draft.Get())) + setting.unit }).
				Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
		})
		kit.Slider(draft, float64(setting.minimum), float64(setting.maximum), 1, label).
			Style(s.Width(s.Percent(100))).Disabled(disabled).
			Value(func() string { return strconv.Itoa(int(draft.Get())) + setting.unit }).
			OnPress(func(down bool) {
				dragging = down
				if !down {
					n.viewAction(commit)()
				}
			}).OnChange(n.viewAction(func() {
			edited = true
			if opacity := draftPointer(); opacity != nil {
				value := int(draft.Peek())
				if value == current.Peek() {
					*opacity = nil
				} else {
					*opacity = &value
				}
			}
			commit()
		}))
	})
	return int(draft.Peek())
}
