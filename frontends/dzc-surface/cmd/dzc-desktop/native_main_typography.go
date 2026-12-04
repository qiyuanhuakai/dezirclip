package main

import (
	"context"
	"strconv"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/uikit"
)

type nativeFontChoices struct {
	main, mono []string
}

type nativeRangeSetting struct {
	key, unit                  string
	minimum, maximum, fallback int
}

var (
	nativeItemSize       = nativeRangeSetting{"app.clipboard_item_font_size", " px", 11, 18, 13}
	nativeTagSize        = nativeRangeSetting{"app.clipboard_tag_font_size", " px", 8, 14, 10}
	nativeSurfaceOpacity = nativeRangeSetting{key: "app.surface_opacity", unit: "%", maximum: 100}
	nativePreviewOpacity = nativeRangeSetting{key: "app.preview_opacity", unit: "%", maximum: 100}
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

	var fonts nativeFontChoices
	if n.fontChoices != nil {
		fonts = *n.fontChoices
	} else {
		if n.fontsFailed {
			ui.Row(c.Key("font-load-error")).ColumnSpan(-1).Gap(8).Wrap().Transition(nativeSettingReveal).Children(func() {
				ui.Text(c, n.text("common_error")).TextColor(c.Theme().TextMuted)
				if n.mainKit().Button(c, uikit.ButtonOptions{Label: n.text("common_retry")}).Clicked() {
					n.findFonts()
				}
			})
		} else {
			n.findFonts()
			ui.Text(c.Key("font-load-status"), n.text("native_loading_fonts")).TextColor(c.Theme().TextMuted).
				ColumnSpan(-1).Transition(nativeSettingReveal)
		}
	}
	n.fontSetting(c, protocol.SettingFontMain, n.text(protocol.SettingFontMainLabel, "Interface font"),
		n.text("font_main_hint"), protocol.SettingFontMainSeedDefault, fonts.main)
	n.fontSetting(c, protocol.SettingFontMono, n.text(protocol.SettingFontMonoLabel, "Monospace font"),
		n.text("font_mono_hint"), protocol.SettingFontMonoSeedDefault, fonts.mono)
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
		fonts, err := n.library.SystemFonts(ctx)
		var choices nativeFontChoices
		for _, font := range fonts {
			if font.IsMono {
				choices.mono = append(choices.mono, font.Family)
			} else {
				choices.main = append(choices.main, font.Family)
			}
		}
		// The available families belong to the renderer, independent of the clipboard session.
		mygo.RunOnMain(func() {
			if window.IsDestroyed() {
				return
			}
			n.readingFonts, n.fontsFailed = false, err != nil
			if err == nil {
				n.fontChoices = &choices
			}
			if n.settingsPaneVisible("appearance") {
				window.Invalidate()
			}
		})
	}()
}

func (n *nativeMain) fontSetting(c *ui.Context, key, label, hint, fallback string, choices []string) {
	kit := n.mainKit()
	system := n.text("font_default_option")
	options := make([]uikit.SelectOption, 1, len(choices)+2)
	options[0] = uikit.SelectOption{Label: system}
	selected := n.displayedSetting(key, fallback)
	found := selected == ""
	for _, family := range choices {
		options = append(options, uikit.SelectOption{Value: family, Label: family, FontFamily: family})
		found = found || family == selected
	}
	if !found {
		options = append(options, uikit.SelectOption{Value: selected, Label: selected, FontFamily: selected})
	}
	kit.SettingsField(c.Key(key), uikit.SettingsFieldOptions{Stacked: true}).Children(func() {
		kit.SettingsFieldLabel(c, label, n.settingsHelpLabel(label), hint)
		_, changed := kit.SearchSelect(c, uikit.SearchSelectOptions{
			Label: label, Placeholder: system, NoMatches: n.text("no_matching_fonts"),
			Value: &selected, Choices: options, Disabled: n.preferenceUnavailable(key),
		})
		if changed {
			n.saveFont(key, selected)
		}
	})
}

func (n *nativeMain) saveFont(key, selected string) {
	n.saveSetting(key, selected)
}

func (n *nativeMain) rangeSetting(c *ui.Context, setting nativeRangeSetting, label, hint string, saved int) int {
	type draft struct {
		value float64
		dirty bool
	}
	kit := n.mainKit()
	row := kit.SettingsField(c.Key(setting.key), uikit.SettingsFieldOptions{Stacked: true, Last: setting == nativeBackgroundOpacity})
	switch setting.key {
	case "app.sound_volume", nativeBackgroundOpacity.key, nativeSurfaceOpacity.key:
		row.Transition(nativeSettingReveal)
	}
	edit := ui.Local(row, setting.key, func() draft { return draft{value: float64(saved)} })
	if !edit.dirty && !n.preferenceController.Pending(setting.key) {
		edit.value = float64(saved)
	}
	row.Children(func() {
		ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
			kit.SettingsFieldLabel(c, label, n.settingsHelpLabel(label), hint).Grow(1)
			kit.SettingsLabel(c, strconv.Itoa(int(edit.value))+setting.unit).FontSize(11).TextColor(c.Theme().TextMuted)
		})
		disabled := n.preferenceBusy(setting.key)
		slider := kit.Slider(c, &edit.value, float64(setting.minimum), float64(setting.maximum), label).
			Step(1).FillWidth().Disabled(disabled)
		edit.dirty = edit.dirty || slider.Changed()
		value := int(edit.value)
		slider.Value(strconv.Itoa(value) + setting.unit)
		// Keep dragging local and save once the pointer is released.
		if edit.dirty && !slider.Pressed() && !disabled {
			edit.dirty = false
			if value != saved {
				switch setting {
				case nativeSurfaceOpacity:
					n.saveOpacity(setting.key, value, &n.surfaceOpacityDraft)
				case nativeBackgroundOpacity:
					n.saveOpacity(setting.key, value, &n.background.opacityDraft)
				default:
					n.saveSetting(setting.key, strconv.Itoa(value))
				}
			}
		}
	})
	return int(edit.value)
}

func (n *nativeMain) saveOpacity(preference string, value int, draft **int) {
	saved := strconv.Itoa(value)
	n.savePreference(preference, saved, 4*time.Second, func(ctx context.Context, epoch uint64) error {
		return n.library.SetSetting(ctx, preference, saved, epoch)
	}, func(error) {
		*draft = nil
	})
}
