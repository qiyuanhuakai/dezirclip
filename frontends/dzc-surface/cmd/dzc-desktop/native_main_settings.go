package main

import (
	"context"
	"log"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/preferences"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/screencapture"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/internal/desktop/platform"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/uikit"
)

type nativeSettingsPane struct {
	uikit.SettingsSection
	draw func()
}

const nativeSplitWidth = 560

func (n *nativeMain) openSettings() {
	if n.showSettings {
		return
	}
	n.resetPreviewSelection()
	n.settingsScroll = ui.ScrollState{}
	n.settingsStackScroll = ui.ScrollState{}
	if n.settingsSection == "privacy" {
		n.settingsSection = "general"
	}
	for _, expanded := range n.settingsOpen {
		*expanded = false
	}
	n.showSettings, n.showEmoji = true, false
}

func (n *nativeMain) closeSettings() {
	n.preferenceController.CancelReset(n.preferenceController.ResetConfirmation())
	if !n.profile.Locked() {
		n.profile.CancelSelection()
		n.showSettings = false
		n.focusPrivacyRules = false
		n.privacyRules.Retire()
		n.updater.CancelConfirmation()
		n.resetOpacityPreviews()
		if n.history.Deferred() {
			n.loadPage()
		}
	}
}

func (n *nativeMain) settingsPaneVisible(section string) bool {
	if !n.showSettings {
		return false
	}
	if n.settingsWide {
		return n.settingsSection == section || n.settingsSection == "" && section == "general"
	}
	open := n.settingsOpen[section]
	return open != nil && *open
}

func (n *nativeMain) settingsView(c *ui.Context, kit uikit.Kit, surfaceOpacity *int) {
	defer func() {
		if !n.settingsPaneVisible("privacy") && n.privacyRules.View().Started {
			n.privacyRules.Retire()
		}
		if !n.settingsPaneVisible("data") {
			n.profile.CancelSelection()
		}
		if !n.settingsPaneVisible("about") {
			n.updater.CancelConfirmation()
		}
	}()
	const horizontalInset, splitGap = 8, 12
	width, _ := c.Size()
	cardWidth := min(width-2*horizontalInset, uikit.SettingsStackMaxWidth)
	if width >= nativeSplitWidth {
		cardWidth = width - 2*horizontalInset - splitGap - kit.SettingsRailWidth()
	}
	if n.preferences["app.show_app_border"] != "false" {
		cardWidth -= 2
	}
	panes := []nativeSettingsPane{
		{uikit.SettingsSection{ID: "general", Label: n.text("general_settings", "General")}, func() { n.generalSettings(c) }},
		{uikit.SettingsSection{ID: "clipboard", Label: n.text("clipboard_settings")}, func() { n.clipboardSettings(c, kit) }},
		{uikit.SettingsSection{ID: "privacy", Label: n.text("privacy_settings")}, func() { n.privacySettings(c, kit) }},
		{uikit.SettingsSection{ID: "appearance", Label: n.text("appearance_settings")}, func() {
			n.appearanceSettings(c, kit, kit.SettingsSectionContentWidth(cardWidth), surfaceOpacity)
		}},
		{uikit.SettingsSection{ID: "applications", Label: n.text("default_apps")}, func() { n.defaultAppsSettings(c) }},
		{uikit.SettingsSection{ID: "data", Label: n.text("data_management")}, func() { n.dataSettings(c) }},
		{uikit.SettingsSection{ID: "tools", Label: n.text("tools_settings")}, func() { n.toolsSettings(c, kit) }},
		{uikit.SettingsSection{ID: "about", Label: n.text("about_settings")}, func() { n.aboutSettings(c, kit) }},
	}
	if n.settingsSection == "" {
		n.settingsSection = "general"
	}
	if width < nativeSplitWidth {
		n.settingsAccordion(c, kit, panes)
		return
	}
	ui.Row(c.Key("settings-split")).FillWidth().Grow(1).Shrink(1).MinHeight(0).AlignItems(ui.Stretch).Gap(splitGap).Padding(12, horizontalInset).Children(func() {
		sections := make([]uikit.SettingsSection, 0, len(panes))
		for _, pane := range panes {
			sections = append(sections, pane.SettingsSection)
		}
		ui.Scroll(c).Shrink(0).FillHeight().MinHeight(0).Children(func() {
			kit.SettingsRail(c, n.text("native_settings_sections"), n.settingsSection, sections, func(id string) {
				n.settingsSection = id
				if id != "appearance" {
					n.resetOpacityPreviews()
				}
				n.settingsScroll = ui.ScrollState{}
			})
		})
		for _, pane := range panes {
			if pane.ID == n.settingsSection {
				content := ui.Scroll(c.Key(pane.ID)).Grow(1).MinWidth(0).FillHeight().MinHeight(0).
					TrackScroll(&n.settingsScroll).Transition(nativePanelEnter)
				n.animateSettingsAppearance(content)
				content.Children(func() {
					if pane.ID == "data" || pane.ID == "about" {
						kit.SettingsSectionCard(c, pane.Label, nil, pane.draw)
						return
					}
					kit.SettingsSectionGrid(c, pane.Label, width, pane.draw)
				})
				break
			}
		}
	})
	ui.Box(c.Key("settings-footer")).FillWidth().Padding(0, horizontalInset, 8).Children(func() { n.settingsFooter(c, kit, true) })
}

func (n *nativeMain) settingsAccordion(c *ui.Context, kit uikit.Kit, panes []nativeSettingsPane) {
	if n.settingsOpen == nil {
		n.settingsOpen = make(map[string]*bool, len(panes))
		for _, pane := range panes {
			open := pane.ID == "privacy" && pane.ID == n.settingsSection
			n.settingsOpen[pane.ID] = &open
		}
	}
	stack := ui.Scroll(c.Key("settings-accordion")).FillWidth().Grow(1).Shrink(1).MinHeight(0).
		AlignItems(ui.Center).TrackScroll(&n.settingsStackScroll)
	n.animateSettingsAppearance(stack)
	stack.Children(func() {
		ui.Column(c).FillWidth().Padding(12, 8).Children(func() {
			uikit.SettingsSectionStack(c, func() {
				for _, pane := range panes {
					open := n.settingsOpen[pane.ID]
					wasOpen := *open
					kit.SettingsSectionCard(c.Key(pane.ID), pane.Label, open, pane.draw)
					if *open && !wasOpen {
						n.settingsSection = pane.ID
					} else if !*open && wasOpen && pane.ID == "appearance" {
						n.resetOpacityPreviews()
					}
				}
				n.settingsFooter(c, kit, false)
			})
		})
	})
}

func (n *nativeMain) animateSettingsAppearance(content ui.Element) {
	const key = "settings-appearance"
	displayed := ui.Local(content, key, func() uint64 { return n.appearanceRevision })
	animateNativeChange(content, key, n.appearanceRevision, displayed)
}

func (n *nativeMain) settingsFooter(c *ui.Context, kit uikit.Kit, compact bool) {
	open := func(address string) {
		if err := n.shell.OpenURL(address); err != nil {
			n.notice = n.text("common_error")
		}
	}
	kit.SettingsFooter(c, uikit.SettingsFooterOptions{
		ProductName: "DezirClip", Feedback: n.text("feedback"), Website: n.text("official_website"),
		Reset: n.text("reset_defaults"), Compact: compact,
		ResetDisabled: n.settingsResetUnavailable(),
		OnFeedback:    func() { open(desktopProjectURL + "/issues") },
		OnReset: func() {
			if !n.settingsResetUnavailable() {
				n.preferenceController.RequestReset(preferenceScope(n.history.State()))
			}
		},
		OnWebsite: func() { open(desktopProjectURL) },
	})
}

func (n *nativeMain) settingsResetUnavailable() bool {
	return n.preferenceUnavailable("") || n.preferenceController.HasWrites() ||
		n.sourceExclusions.Pending() || n.customPrivacyRules.Pending() ||
		n.screenshot.Busy() || n.shortcutSave.Pending() || n.appearanceChanging() || n.queueCount.View().Clearing
}

func (n *nativeMain) confirmSettingsReset(reset *preferences.Reset) {
	scope := preferenceScope(n.history.State())
	if !n.preferenceController.ConfirmReset(reset, scope, !n.showSettings || n.settingsResetUnavailable()) {
		return
	}
	n.mutating, n.notice = true, ""
	session := n.session
	go func() {
		// The reset event can renew the presentation before the resident
		// acknowledges the completed request. Keep its bounded reply read alive.
		err := n.shell.ResetSettings(context.WithoutCancel(session), scope.Epoch)
		n.update(session, func() {
			if err != nil && n.preferenceController.ResetFailed(reset, preferenceScope(n.history.State())) {
				n.mutating = false
				n.notice = n.text("reset_failed") + err.Error()
			}
		})
	}()
}

type nativeBooleanSetting struct {
	key, label string
	initial    bool
}

func (n *nativeMain) booleanSettings(c *ui.Context, settings ...nativeBooleanSetting) {
	for _, setting := range settings {
		enabled := n.displayedToggle(setting.key, setting.initial)
		if n.mainKit().SettingsToggle(c.Key(setting.key), &enabled, setting.label).Disabled(n.preferenceUnavailable(setting.key)).Changed() {
			n.saveSetting(setting.key, strconv.FormatBool(enabled))
		}
	}
}

func (n *nativeMain) booleanSettingWithHelp(c *ui.Context, key, label, hint string, initial bool) {
	enabled := n.displayedToggle(key, initial)
	if n.mainKit().SettingsToggleField(c.Key(key), &enabled, label, n.settingsHelpLabel(label), hint, n.preferenceUnavailable(key)) {
		n.saveSetting(key, strconv.FormatBool(enabled))
	}
}

func (n *nativeMain) settingEnabled(key string, initial bool) bool {
	if setting, ok := n.preferences[key]; ok {
		return setting == "true"
	}
	return initial
}

func (n *nativeMain) generalSettings(c *ui.Context) {
	kit := n.mainKit()
	n.loginSettings(c)
	const trayKey = "app.hide_tray_icon"
	hideTray := n.displayedToggle(trayKey, false)
	if kit.SettingsToggleField(c.Key(trayKey), &hideTray, n.text("hide_tray_icon"), "", "", n.preferenceUnavailable(trayKey)) {
		n.savePreference(trayKey, strconv.FormatBool(hideTray), 4*time.Second, func(ctx context.Context, epoch uint64) error {
			return n.shell.SetTrayVisible(ctx, !hideTray, epoch)
		}, nil)
	}
	if dockingAvailable() {
		n.booleanSettingWithHelp(c, "app.edge_docking", n.text("edge_docking"), n.text("edge_docking_hint"), false)
	}
	if !platform.NativeWayland() || (platform.IsLayerShell(n.window) && platform.SupportsLayerPointerProbe()) {
		n.booleanSettingWithHelp(c, "app.follow_mouse", n.text("follow_mouse"), "", true)
	}
	n.idleSettings(c)
	n.soundSettings(c)
	if !platform.NativeWayland() {
		n.booleanSettingWithHelp(c, "app.silent_start", n.text("silent_start"), n.text("silent_start_hint"), true)
	}
	n.booleanSettingWithHelp(c, "app.show_search_box", n.text("show_search_box"), n.text("show_search_box_hint"), true)
	n.booleanSettingWithHelp(c, "app.show_scroll_top_button", n.text("scroll_top_button"), n.text("scroll_top_button_hint"), true)
	n.booleanSettingWithHelp(c, "app.emoji_panel_enabled", n.text("emoji_panel_enabled"), n.text("emoji_panel_enabled_hint"), false)
	n.booleanSettingWithHelp(c, "app.tag_manager_enabled", n.text("tag_manager_enabled"), n.text("tag_manager_enabled_hint"), true)
	n.booleanSettingWithHelp(c, protocol.SettingArrowKeySelection, n.text(protocol.SettingArrowKeySelectionLabel), n.text("arrow_key_selection_hint"), protocol.SettingArrowKeySelectionSeedDefault)
	const previewKey = "app.preview_keyboard_enabled"
	preview := n.displayedToggle(previewKey, false)
	label := n.text("preview_keyboard_enabled")
	if kit.SettingsDetailToggle(c.Key(previewKey), &preview, label, n.settingsHelpLabel(label), n.text("preview_keyboard_enabled_hint"),
		n.preferenceBusy(previewKey) || !n.displayedToggle(protocol.SettingArrowKeySelection, protocol.SettingArrowKeySelectionSeedDefault)) {
		n.saveSetting(previewKey, strconv.FormatBool(preview))
	}
	if runtime.GOOS == "windows" {
		n.adminRestartSetting(c, kit)
	}
}

func (n *nativeMain) adminRestartSetting(c *ui.Context, kit uikit.Kit) {
	label := n.text("restart_as_admin")
	kit.SettingsField(c.Key("restart-as-admin"), uikit.SettingsFieldOptions{}).Children(func() {
		kit.SettingsInlineLabel(c, label, n.settingsHelpLabel(label), n.text("restart_as_admin_hint"))
		if kit.SettingsDataAction(c, n.text("restart"), "", n.session == nil || n.history.State().ServiceInstanceId == "" || n.mutating).Clicked() {
			n.restartingAdmin, n.mutating, n.adminRestartFailed = true, true, false
			window := n.window
			go func() {
				err := n.shell.RestartAsAdmin(context.Background())
				window.Update(func() {
					n.restartingAdmin, n.mutating, n.adminRestartFailed = false, false, err != nil
				})
			}()
		}
	})
	if n.adminRestartFailed {
		ui.Text(c.Key("restart-as-admin-error"), n.text("native_restart_as_admin_failed")).
			TextColor(c.Theme().Danger).Wrap().Transition(nativeSettingReveal)
	}
}

func (n *nativeMain) idleSettings(c *ui.Context) {
	const enabled = "app.idle_destroy_enabled"
	n.booleanSettingWithHelp(c, enabled, n.text("idle_destroy_enabled"), n.text("idle_destroy_enabled_hint"), false)
	if n.displayedToggle(enabled, false) {
		n.numberSetting(c, "app.idle_destroy_seconds", n.text("idle_destroy_seconds"), n.text("idle_destroy_seconds_hint"),
			defaultIdleSeconds, minIdleSeconds, maxIdleSeconds)
	}
}

func (n *nativeMain) soundSettings(c *ui.Context) {
	const enabled = "app.sound_enabled"
	n.booleanSettingWithHelp(c, enabled, n.text("sound_effects"), "", false)
	if n.displayedToggle(enabled, false) {
		volume := nativeRangeSetting{key: "app.sound_volume", unit: "%", maximum: 100, fallback: 70}
		n.rangeSetting(c, volume, n.text("sound_volume"), "", volume.value(n.preferences))
		const key = "app.sound_paste_enabled"
		ui.Column(c.Key("paste-sound-detail")).MinWidth(0).Transition(nativeSettingReveal).Children(func() {
			n.booleanSettingWithHelp(c, key, n.text("paste_sound"), "", true)
		})
	}
}

func (n *nativeMain) clipboardSettings(c *ui.Context, kit uikit.Kit) {
	n.retentionSettings(c)
	n.booleanSettingWithHelp(c, "app.deduplicate", n.text("merge_duplicates", "Merge duplicate entries"), n.text("merge_duplicates_hint"), true)
	n.booleanSettings(c, nativeBooleanSetting{protocol.SettingCaptureFiles, n.text(protocol.SettingCaptureFilesLabel, "Capture copied files"), protocol.SettingCaptureFilesSeedDefault})
	n.booleanSettingWithHelp(c, "app.capture_rich_text", n.text("capture_rich_text"), n.text("capture_rich_text_hint"), false)
	n.shortcutSetting(c, "app.search_hotkey", n.text("search_hotkey_label"), "Alt+F")
	if platform.NativeWayland() {
		ui.Text(c.Key("manual-paste-hint"), n.text("wayland_manual_paste_hint")).TextColor(c.Theme().TextMuted).Wrap()
	} else {
		n.shortcutSetting(c, "app.rich_paste_hotkey", n.text("rich_paste_hotkey_label"), "Ctrl+Shift+Z")
		n.booleanSettingWithHelp(c, "app.delete_after_paste", n.text("delete_after_paste", "Delete entries after pasting"), "", false)
		n.booleanSettingWithHelp(c, "app.move_to_top_after_paste", n.text("move_to_top_after_paste", "Move pasted entries to top"), n.text("move_to_top_after_paste_hint"), true)
		n.pasteMethodSetting(c, kit)
	}
	n.sequentialSettings(c)
	n.globalShortcutSettings(c)
}

func (n *nativeMain) privacySettings(c *ui.Context, kit uikit.Kit) {
	n.drawPrivacySession(c.Key("privacy-session-settings"), kit)
	n.drawPrivacyRules(c)
	n.booleanSettingWithHelp(c, "app.privacy_protection", n.text("privacy_protection"), n.text("privacy_protection_hint"), true)
	n.drawPrivacyDetection(c, kit)
}

func (n *nativeMain) appearanceSettings(c *ui.Context, kit uikit.Kit, width float32, surfaceOpacity *int) {
	kit.SettingsField(c.Key("theme"), uikit.SettingsFieldOptions{Stacked: true}).ColumnSpan(-1).Children(func() {
		n.themeSettings(c, kit, width)
	})
	n.settingChoices(c, kit, "app.color_mode", n.text("color_mode", "Color mode"), "system", []uikit.SelectOption{
		{Value: "system", Label: n.text("mode_system")}, {Value: "light", Label: n.text("mode_light")}, {Value: "dark", Label: n.text("mode_dark")},
	})
	n.settingChoices(c, kit, "app.language", n.text("language"), string(n.language()), []uikit.SelectOption{
		{Value: "zh", Label: "简体"}, {Value: "tw", Label: "繁體"}, {Value: "en", Label: "English"},
	})
	n.booleanSettingWithHelp(c, "app.show_app_border", n.text("show_app_border", "Show window border"), n.text("show_app_border_hint"), true)
	n.booleanSettingWithHelp(c, "app.compact_mode", n.text("compact_mode", "Compact history"), n.text("compact_mode_hint"), false)
	n.typographySettings(c)
	previewOpacity := opacityPreference(n.preferences["app.preview_opacity"], n.preferences["app.surface_opacity"])
	n.rangeSetting(c, nativePreviewOpacity, n.text("preview_opacity"), n.text("preview_opacity_hint"), previewOpacity)
	n.backgroundSettings(c, kit)
	if surfaceOpacity != nil {
		*surfaceOpacity = n.drawSurfaceOpacity(c, *surfaceOpacity)
	}
}

func (n *nativeMain) drawSurfaceOpacity(c *ui.Context, displayed int) int {
	saved := opacityPreference(n.preferences["app.surface_opacity"])
	live := n.rangeSetting(c, nativeSurfaceOpacity, n.text("surface_opacity", "Surface opacity"), "", saved)
	if live != displayed {
		c.Invalidate()
	}
	if live == saved {
		n.surfaceOpacityDraft = nil
	} else {
		n.surfaceOpacityDraft = &live
	}
	return live
}

func (n *nativeMain) resetOpacityPreviews() {
	n.surfaceOpacityDraft, n.background.opacityDraft = nil, nil
}

func (n *nativeMain) settingChoices(c *ui.Context, kit uikit.Kit, key, label, fallback string, options []uikit.SelectOption) {
	row := kit.SettingsField(c.Key(key), uikit.SettingsFieldOptions{Stacked: true, Last: key == "app.language"})
	switch key {
	case nativeQuickPasteLayout.Key, "app.quick_paste_full_sectors", "app.quick_paste_half_sectors":
		row.Transition(nativeSettingReveal)
	}
	row.Children(func() {
		kit.SettingsLabel(c, label).Margin(0, 0, 8, 0)
		value := n.displayedSetting(key, fallback)
		if value == "" {
			value = fallback
		}
		disabled := n.preferenceUnavailable(key)
		kit.SettingsChoices(c, label, value, options, false, disabled, func(value string) { n.saveSetting(key, value) })
	})
}

func (n *nativeMain) settingsHelpLabel(label string) string {
	return n.text("settings_help") + ": " + label
}

var nativeQuickPasteLayout = protocol.QuickPasteLayoutSetting()

func (n *nativeMain) toolsSettings(c *ui.Context, kit uikit.Kit) {
	kit.CaptureSettingsHeading(c.Key("capture-settings-heading"), n.text("capture_settings"))
	if message := n.screenshotSettingsHint(); message != "" {
		ui.Text(c.Key("screenshot-capability"), message).TextColor(c.Theme().TextMuted).Wrap().ColumnSpan(-1)
	} else {
		n.screenshotSettings(c, kit)
	}
	n.quickPasteSettings(c, kit)
	n.booleanSettingWithHelp(c, "app.ocr_enabled", n.text("ocr_enabled"), n.text("ocr_enabled_hint"), true)
	n.drawOCREngine(c.Key("ocr-engine-status"), kit)
	n.cliSettings(c, kit)
}

type nativeScreenshotCapability uint8

const (
	nativeScreenshotUnchecked nativeScreenshotCapability = iota
	nativeScreenshotChecking
	nativeScreenshotAvailable
	nativeScreenshotUnavailable
	nativeScreenshotProbeFailed
)

func (n *nativeMain) screenshotSettingsHint() string {
	if !platform.NativeWayland() {
		return ""
	}
	if n.waylandPlatform != nil {
		if hint := n.waylandScreenshotPortalHint(); hint != "" {
			return hint
		}
	}
	switch n.screenshotCapability {
	case nativeScreenshotAvailable:
		return ""
	case nativeScreenshotUnavailable:
		if n.waylandPlatform != nil {
			return n.text("wayland_screenshot_delivery_unavailable")
		}
		return n.text("platform_capabilities_unavailable")
	case nativeScreenshotProbeFailed:
		return n.text("platform_capabilities_unavailable")
	}
	if n.waylandPlatformReady || n.waylandPlatform != nil {
		n.probeWaylandScreenshot()
	}
	return n.text("platform_capabilities_checking")
}

func (n *nativeMain) probeWaylandScreenshot() {
	if n.screenshotCapability != nativeScreenshotUnchecked || n.session == nil || n.library == nil ||
		n.history.State().ServiceInstanceId == "" {
		return
	}
	n.screenshotCapability = nativeScreenshotChecking
	session, owner := n.session, n.library.owner
	go func() {
		ctx, cancel := context.WithTimeout(session, 3*time.Second)
		defer cancel()
		var capabilities protocol.CapabilityReport
		err := owner.DesktopCall(ctx, protocol.MethodCapabilities, protocol.EmptyParams{}, "CapabilityReport", &capabilities)
		n.updateIfChanged(session, func() bool {
			switch {
			case err != nil:
				n.screenshotCapability = nativeScreenshotProbeFailed
			case screencapture.FromMethods(capabilities.Methods).Available:
				n.screenshotCapability = nativeScreenshotAvailable
			default:
				n.screenshotCapability = nativeScreenshotUnavailable
			}
			return n.settingsPaneVisible("tools")
		})
	}()
}

func (n *nativeMain) screenshotSettings(c *ui.Context, kit uikit.Kit) {
	n.panelCheckbox(c.Key("screenshot-enabled"), kit, "screenshot", "app.screenshot_enabled",
		n.text("screenshot_enabled"), n.text("screenshot_enabled_hint"))
	if n.nativePanelDetailsVisible("app.screenshot_enabled") {
		n.shortcutSetting(c, "app.screenshot_hotkey", n.text("screenshot_hotkey"), "Ctrl+Shift+A")
		n.shortcutSetting(c, "app.screenshot_full_hotkey", n.text("screenshot_full_hotkey"), "Ctrl+Shift+F")
		if platform.NativeWayland() && !n.shortcutRecorderSupported() {
			hint := strings.NewReplacer("{full}", "dezirclip-mygo --"+screenshotActivation,
				"{region}", "dezirclip-mygo --"+regionScreenshotActivation).
				Replace(n.text("wayland_screenshot_launchers"))
			ui.Text(c.Key("screenshot-launchers"), hint).TextColor(c.Theme().TextMuted).Wrap().ColumnSpan(-1)
		}
		ui.Column(c.Key("capture-now")).ColumnSpan(-1).Transition(nativeSettingReveal).Children(func() {
			kit.CaptureSettingsActions(c, uikit.CaptureSettingsActionsOptions{
				Label: n.text("capture_now"), Region: n.text("capture_region_now"), Full: n.text("capture_full_now"),
				Disabled: n.preferenceUnavailable("app.screenshot_enabled") || !n.settingEnabled("app.screenshot_enabled", true) || n.screenshot.Busy(),
				OnRegion: func() { n.captureScreenshot(false) }, OnFull: func() { n.captureScreenshot(true) },
				Error: n.screenshotError(),
			})
		})
	}
}

func (n *nativeMain) quickPasteSettings(c *ui.Context, kit uikit.Kit) {
	n.panelCheckbox(c.Key("quick-paste-enabled"), kit, "quick-paste", "app.quick_paste_enabled",
		n.text("quick_paste_enabled"), n.text("quick_paste_enabled_hint"))
	if n.nativePanelDetailsVisible("app.quick_paste_enabled") {
		n.shortcutSetting(c, "app.quick_paste_hotkey", n.text("quick_paste_hotkey_label"), "Ctrl+Shift+V")
		if platform.NativeWayland() {
			if !n.shortcutRecorderSupported() {
				hint := strings.ReplaceAll(n.text("wayland_quick_paste_launcher"), "{command}", "dezirclip-mygo --"+quickPasteActivation)
				ui.Text(c.Key("quick-paste-launcher"), hint).TextColor(c.Theme().TextMuted).Wrap().ColumnSpan(-1)
			}
			kit.SettingsDataActions(c.Key("open-quick-paste"), func() {
				kit.SettingsDataAction(c, n.text("open_quick_paste"), "", n.preferenceUnavailable("app.quick_paste_enabled")).
					OnClick(func() {
						if n.session != nil {
							go func(session context.Context) {
								if err := n.shell.ShowQuickPaste(session); err != nil {
									log.Printf("Opening quick paste: %v", err)
								}
							}(n.session)
						}
					})
			})
		}
		layoutChoices := make([]uikit.SelectOption, 0, len(nativeQuickPasteLayout.Values))
		for _, value := range nativeQuickPasteLayout.Values {
			layoutChoices = append(layoutChoices, uikit.SelectOption{Value: value, Label: n.text(nativeQuickPasteLayout.OptionLabelKeys[value])})
		}
		n.settingChoices(c, kit, nativeQuickPasteLayout.Key, n.text(nativeQuickPasteLayout.LabelKey), "list", layoutChoices)
		if n.displayedSetting(nativeQuickPasteLayout.Key, "list") == "ring" {
			options := make([]uikit.SelectOption, 0, 10)
			for count := 3; count <= 12; count++ {
				value := strconv.Itoa(count)
				options = append(options, uikit.SelectOption{Value: value, Label: value})
			}
			n.settingChoices(c, kit, "app.quick_paste_full_sectors", n.text("quick_paste_full_sectors"), "8", options)
			if !platform.NativeWayland() || platform.SupportsLayerOutput() {
				n.settingChoices(c, kit, "app.quick_paste_half_sectors", n.text("quick_paste_half_sectors"), "5", options[:6])
			}
		}
		if !platform.NativeWayland() {
			ui.Column(c.Key("quick-paste-renderer")).MinWidth(0).Transition(nativeSettingReveal).Children(func() {
				kit.SettingsField(c, uikit.SettingsFieldOptions{Detail: true}).Children(func() {
					kit.SettingsDetailLabel(c, n.text("quick_paste_renderer"))
					ui.Text(c, "MyGo Native").FontSize(12).TextColor(c.Theme().TextMuted).Wrap()
				})
			})
		}
	}
}

func (n *nativeMain) nativePanelDetailsVisible(key string) bool {
	// The resident acknowledges enabling the panel after registering its shortcuts.
	return n.settingEnabled(key, true) && n.displayedToggle(key, true)
}

func (n *nativeMain) panelCheckbox(c *ui.Context, kit uikit.Kit, id, key, label, hint string) {
	enabled := n.displayedToggle(key, true)
	disabled := n.preferenceUnavailable(key) || n.screenshot.Busy()
	if kit.SettingsToggleField(c, &enabled, label, n.settingsHelpLabel(label), hint, disabled) {
		n.savePreference(key, strconv.FormatBool(enabled), 4*time.Second, func(ctx context.Context, epoch uint64) error {
			return n.shell.SetNativePanelEnabled(ctx, id, enabled, epoch)
		}, nil)
	}
}

func (n *nativeMain) screenshotError() string {
	if !n.screenshot.Failed() {
		return ""
	}
	return n.text("screenshot_failed", "Could not capture a screenshot.")
}

func (n *nativeMain) screenshotAuthority() screencapture.Authority {
	state := n.history.State()
	return screencapture.Authority{Instance: state.ServiceInstanceId, Epoch: state.PrivacyEpoch}
}

func (n *nativeMain) captureScreenshot(full bool) {
	if n.session == nil || n.mutating {
		return
	}
	action := n.screenshot.Begin(full, n.screenshotAuthority())
	if action == nil {
		return
	}
	n.notice = ""
	session := n.session
	go func() {
		err := n.shell.Capture(session, action.Full, action.Authority.Instance, action.Authority.Epoch)
		n.update(session, func() {
			switch n.screenshot.Complete(action, n.screenshotAuthority(), err) {
			case screencapture.CaptureFailed:
				if !n.showSettings {
					n.notice = n.screenshotError()
				}
			case screencapture.FullDelivered:
				if !platform.NativeWayland() {
					n.notice = n.text("screenshot_captured")
				}
			}
		})
	}()
}
