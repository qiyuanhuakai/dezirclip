package main

import (
	"context"
	"log"
	"maps"
	"strconv"
	"time"

	"github.com/egoist/mygo"
	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/preferences"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/winv"
)

func (n *nativeMain) saveSetting(key, value string) {
	if saved, ok := n.preferences[key]; ok && saved == value {
		return
	}
	instance := n.history.State().ServiceInstanceId
	n.savePreference(key, value, 4*time.Second, func(ctx context.Context, epoch uint64) error {
		if key == "app.sequential_mode" {
			return n.library.ConfigurePasteQueueOwned(ctx, protocol.QueueSettingParams{
				ServiceInstanceId: instance, ExpectedEpoch: epoch, Key: key, Value: value,
			})
		}
		return n.library.SetSetting(ctx, key, value, epoch)
	}, nil)
}

func (n *nativeMain) preferenceUnavailable(key string) bool {
	return n.session == nil || n.history.State().ServiceInstanceId == "" || n.preferenceBusy(key)
}

func (n *nativeMain) preferenceBusy(key string) bool {
	return n.mutating || n.preferenceController.Pending(key)
}

// Show pending writes in their controls and dependent settings. Clipboard and
// platform behavior still uses the acknowledged values in preferences.
func (n *nativeMain) displayedSetting(key, fallback string) string {
	return n.preferenceController.Displayed(n.preferences, key, fallback)
}

func (n *nativeMain) displayedToggle(key string, initial bool) bool {
	return n.displayedSetting(key, strconv.FormatBool(initial)) == "true"
}

// A profile created by the Service may not have any desktop defaults stored.
func silentStartEnabled(settings map[string]string) bool {
	value, present := settings[protocol.SettingSilentStart]
	if !present {
		return protocol.SettingSilentStartSeedDefault
	}
	return value == "true"
}

func preferenceScope(state protocol.RuntimeState) preferences.Scope {
	return preferences.Scope{Host: state.ServiceInstanceId, Epoch: state.PrivacyEpoch}
}

func (n *nativeMain) savePreference(key, value string, timeout time.Duration, write func(context.Context, uint64) error, finish func(error)) {
	n.savePreparedPreference(key, value, timeout, write, nil, finish)
}

func (n *nativeMain) savePreparedPreference(key, value string, timeout time.Duration, write func(context.Context, uint64) error, staged *stagedTheme, finish func(error)) {
	if n.session == nil || n.mutating {
		return
	}
	scope := preferenceScope(n.history.State())
	ticket := n.preferenceController.BeginWrite(scope, key, value)
	if ticket == nil {
		return
	}
	if n.notice == n.text("native_setting_save_failed") {
		n.notice = ""
	}
	session := n.session
	go func() {
		ctx, cancel := context.WithTimeout(session, timeout)
		defer cancel()
		err := write(ctx, scope.Epoch)
		n.updateIfChanged(session, func() bool {
			resetWasDisabled := n.showSettings && n.settingsResetUnavailable()
			if !n.preferenceController.FinishWrite(ticket, preferenceScope(n.history.State())) {
				n.readViewSettings()
				return n.preferenceVisible(key) || resetWasDisabled != (n.showSettings && n.settingsResetUnavailable())
			}
			if err == nil {
				n.activating = staged
				n.applySavedSetting(key, value)
				n.activating = nil
			} else {
				log.Printf("Native preference %s: %v", key, err)
				n.notice = n.text("native_setting_save_failed")
			}
			if finish != nil {
				finish(err)
			}
			if err != nil {
				// A lost acknowledgement can follow a successful Host write.
				n.refreshViewSettings()
			} else {
				n.readViewSettings()
			}
			return err != nil || n.preferenceVisible(key) ||
				resetWasDisabled != (n.showSettings && n.settingsResetUnavailable())
		})
	}()
}

func (n *nativeMain) applySavedSetting(key, value string) {
	if settings := n.preferenceController.Saved(n.preferences, key, value); settings != nil {
		n.applyViewSettings(settings)
	}
}

func (n *nativeMain) togglePin() {
	const key = "app.window_pinned"
	pinned := !n.pinned
	n.savePreference(key, strconv.FormatBool(pinned), 4*time.Second, func(ctx context.Context, epoch uint64) error {
		return n.library.SetWindowPinned(ctx, pinned, epoch)
	}, func(err error) {
		if err == nil {
			n.shell.dock.autoPinned = false
			n.syncWindowPin()
		}
	})
}

// Coalesce preference notifications while keeping the live history, scroll
// positions and selection owned by the current presentation.
func (n *nativeMain) refreshViewSettings() {
	if n.session == nil || n.history.State().ServiceInstanceId == "" {
		return
	}
	n.preferenceController.Invalidate()
	n.readViewSettings()
}

func (n *nativeMain) readViewSettings() {
	if n.session == nil {
		return
	}
	session, state := n.session, n.history.State()
	ticket := n.preferenceController.BeginRead(preferenceScope(state), n.appearanceChanging() || n.winV.Changing())
	if ticket == nil {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(session, 4*time.Second)
		defer cancel()
		settings, err := n.library.reader().PreferenceValues(ctx, state)
		n.updateIfChanged(session, func() bool {
			switch n.preferenceController.FinishRead(ticket, preferenceScope(n.history.State()),
				n.appearanceChanging() || n.winV.Changing(), err == nil && settings != nil) {
			case preferences.RetryRead:
				n.readViewSettings()
			case preferences.ApplyRead:
				return n.applyViewSettings(settings)
			}
			return false
		})
	}()
}

func (n *nativeMain) updateIfChanged(session context.Context, apply func() bool) {
	if session == nil || session.Err() != nil {
		return
	}
	mygo.RunOnMain(func() {
		if n.window != nil && !n.window.IsDestroyed() && session.Err() == nil && n.session == session && apply() {
			n.syncNativeView()
			n.window.Invalidate()
		}
	})
}

func (n *nativeMain) applyViewSettings(settings map[string]string) bool {
	previous := n.preferences
	if maps.Equal(previous, settings) {
		return false
	}
	repaint := false
	for key, value := range settings {
		if old, ok := previous[key]; (!ok || old != value) && n.preferenceVisible(key) {
			repaint = true
			break
		}
	}
	if !repaint {
		for key := range previous {
			if _, ok := settings[key]; !ok && n.preferenceVisible(key) {
				repaint = true
				break
			}
		}
	}
	background := n.backgroundKey(n.history.State())
	oldBase, oldMode, oldImported := n.themeBase(), n.mode, n.importedTheme
	n.configured(settings)
	n.syncClipboardSearch()
	layoutThemeChanged := previous["app.theme_layout"] != settings["app.theme_layout"] || oldBase != n.themeBase() || oldImported != n.importedTheme
	if layoutThemeChanged || oldMode != n.mode {
		n.appearanceMotionUntil = time.Now().Add(nativeAppearanceMotion)
	}
	interfaceFontChanged := nativeInterfaceFont(previous) != nativeInterfaceFont(settings)
	if layoutThemeChanged || mainLanguage(previous["app.language"]) != n.language() || interfaceFontChanged {
		n.appearanceRevision++
	}
	if layoutThemeChanged || interfaceFontChanged ||
		(previous["app.compact_mode"] == "true") != (settings["app.compact_mode"] == "true") ||
		nativeItemSize.value(previous) != nativeItemSize.value(settings) ||
		nativeTagSize.value(previous) != nativeTagSize.value(settings) ||
		previous[protocol.SettingFontMono] != settings[protocol.SettingFontMono] {
		n.historyLayoutRevision++
	}
	if panel := n.emoji; panel != nil && panel.favoriteModel.Ready() && previous["app.emoji_favorites"] != settings["app.emoji_favorites"] {
		panel.favoriteModel.UpdateOrder(settings["app.emoji_favorites"])
		if panel.display != nil {
			panel.display.favorites.Notify()
		}
	}
	n.refreshEmojiPanel()
	if next := n.backgroundKey(n.history.State()); background != next && n.session != nil && n.window != nil {
		if background.path != "" && next.path == "" && n.background.bitmap != nil {
			n.appearanceMotionUntil = time.Now().Add(nativeAppearanceMotion)
		}
		n.loadBackground()
	} else if previous[nativeBackgroundOpacity.key] != settings[nativeBackgroundOpacity.key] && n.window != nil {
		n.animateBackground()
	}
	if n.preview == nil || n.preview.opacity == nil {
		return previous == nil || repaint
	}
	key := nativePreviewOpacity.key
	opacity := opacityPreference(settings[key])
	if opacity != opacityPreference(previous[key]) {
		control := n.preview.opacity
		if control.applyPreference(opacity) && control.window != nil {
			control.window.Invalidate()
		}
	}
	return previous == nil || repaint
}

// A preference always enters the acknowledged snapshot. A frame is needed
// only when the current view uses it. Window-wide appearance is the default.
func (n *nativeMain) preferenceVisible(key string) bool {
	switch key {
	case "app.window_width", "app.window_height", "app.disable_webview_gpu",
		"app.classification_enabled", "app.hidden_filter_chips", "app.quick_paste_renderer",
		"app.rich_text_snapshot_cache_limit", "app.rich_text_snapshot_preview", "app.search_fuzzy_enabled",
		"app.search_regex_enabled", "app.tag_manager_size":
		return false
	case nativeEmojiTabSetting, "app.emoji_favorites":
		return false
	case "app.emoji_panel_enabled":
		return n.showEmoji || n.historyHeaderVisible() || n.settingsPaneVisible("general")
	case "app.show_search_box", "app.tag_manager_enabled":
		return n.historyHeaderVisible() || n.settingsPaneVisible("general")
	case "app.show_scroll_top_button":
		return !n.historyCovered() || n.settingsPaneVisible("general")
	case "app.hide_tray_icon", "app.follow_mouse", protocol.SettingSilentStart,
		"app.idle_destroy_enabled", "app.sound_enabled", "app.edge_docking",
		protocol.SettingArrowKeySelection, "app.preview_keyboard_enabled", mainShortcutSetting, winv.Setting:
		return n.settingsPaneVisible("general")
	case "app.idle_destroy_seconds":
		return n.settingsPaneVisible("general") && n.displayedToggle("app.idle_destroy_enabled", false)
	case "app.sound_volume", "app.sound_paste_enabled":
		return n.settingsPaneVisible("general") && n.displayedToggle("app.sound_enabled", false)
	case protocol.SettingCaptureFiles, "app.capture_rich_text", "app.deduplicate", "app.delete_after_paste",
		"app.move_to_top_after_paste", nativePasteMethodKey, "app.persistent", "app.sequential_mode",
		"app.rich_paste_hotkey", "app.search_hotkey":
		return n.settingsPaneVisible("clipboard")
	case protocol.SettingPersistentLimitEnabled:
		return n.settingsPaneVisible("clipboard") && n.displayedToggle("app.persistent", false)
	case protocol.SettingPersistentLimit:
		return n.preferenceVisible(protocol.SettingPersistentLimitEnabled) && n.displayedToggle(protocol.SettingPersistentLimitEnabled, protocol.SettingPersistentLimitEnabledSeedDefault)
	case "app.sequential_hotkey":
		return n.settingsPaneVisible("clipboard") && n.displayedToggle("app.sequential_mode", false)
	case sourceExclusionsSetting:
		return n.settingsPaneVisible("privacy") || sourceIdentityUnavailable() && !n.showSettings
	case "app.privacy_protection", "app.privacy_session_hotkey":
		return n.settingsPaneVisible("privacy")
	case "app.privacy_protection_kinds":
		return n.settingsPaneVisible("privacy") && n.privacyKindsOpen
	case customPrivacySetting:
		return n.settingsPaneVisible("privacy") && n.privacyCustomOpen
	case "app.text", "app.rich_text", "app.image", "app.video", "app.code", "app.url":
		return n.settingsPaneVisible("applications")
	case "app.quick_paste_enabled", "app.screenshot_enabled", "app.ocr_enabled":
		return n.settingsPaneVisible("tools")
	case protocol.SettingQuickPasteLayout, "app.quick_paste_hotkey":
		return n.settingsPaneVisible("tools") && n.nativePanelDetailsVisible("app.quick_paste_enabled")
	case "app.quick_paste_full_sectors", "app.quick_paste_half_sectors":
		return n.preferenceVisible(protocol.SettingQuickPasteLayout) && n.displayedSetting(protocol.SettingQuickPasteLayout, "list") == "ring"
	case "app.screenshot_hotkey", "app.screenshot_full_hotkey":
		return n.settingsPaneVisible("tools") && n.nativePanelDetailsVisible("app.screenshot_enabled")
	case "app.compact_mode", "app.clipboard_item_font_size", "app.clipboard_tag_font_size":
		return !n.historyCovered() || n.settingsPaneVisible("appearance")
	case "app.preview_opacity":
		return n.settingsPaneVisible("appearance")
	case protocol.SettingUpdateChannel, protocol.SettingUpdateAutoCheck:
		_, confirming := n.updater.Confirmation()
		return n.settingsPaneVisible("about") || confirming
	default:
		return true
	}
}

func (n *nativeMain) historyHeaderVisible() bool {
	return !n.showSettings && !n.showEmoji && n.tagLibrary == nil
}
