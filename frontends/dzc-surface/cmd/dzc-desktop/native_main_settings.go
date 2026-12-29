package main

import (
	"context"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/preferences"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/screencapture"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/internal/desktop/platform"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/internal/windowappearance"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/controls"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/patterns"
)

type nativeSettingsPane struct {
	patterns.FormSection
	draw func()
}

type nativeSettingsView struct {
	form        *patterns.Form
	inputs      *patterns.Inputs
	section     *ui.Signal[string]
	bindings    map[uint64]func()
	nextBinding uint64
	editors     map[string]*settingsEditor
	reflow      *settingsReflow
}

func nativeSettingsValue[T comparable](n *nativeMain, read func() T) *ui.Signal[T] {
	signal := ui.NewSignal(read())
	if view := n.settingsUI; view != nil {
		view.nextBinding++
		key := view.nextBinding
		view.bindings[key] = func() { signal.Set(read()) }
		ui.OnCleanup(func() { delete(view.bindings, key) })
	}
	return signal
}

func (n *nativeMain) syncSettingsView() {
	if view := n.settingsUI; view != nil {
		if n.settingsSection != "" {
			view.section.Set(n.settingsSection)
		}
		for _, publish := range view.bindings {
			publish()
		}
	}
}

const nativeSplitWidth = 560

func (n *nativeMain) openSettings() {
	if n.showSettings {
		return
	}
	n.resetPreviewSelection()
	n.settingsScroll = ui.NewScrollState()
	n.settingsStackScroll = ui.NewScrollState()
	if n.settingsSection == "privacy" {
		n.settingsSection = "general"
	}
	for _, expanded := range n.settingsOpen {
		expanded.Set(false)
	}
	n.showSettings, n.showEmoji = true, false
	n.gnomeSetup.explain = false
	if n.gnomeSetup.state != "pending_login" {
		n.refreshGnomeSetup()
	}
	n.refreshPasteOptions()
}

func (n *nativeMain) closeSettings() {
	n.macPaste.scroll = false
	n.preferenceController.CancelReset(n.preferenceController.ResetConfirmation())
	if !n.profile.Locked() {
		n.profile.CancelSelection()
		n.cancelShortcut()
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
	return open != nil && open.Peek()
}

func (n *nativeMain) retireInactiveSettings() {
	if form := n.shortcut; form != nil && form.open {
		section := "clipboard"
		switch form.key {
		case "app.screenshot_hotkey", "app.screenshot_full_hotkey", "app.quick_paste_hotkey":
			section = "tools"
		}
		if !n.settingsPaneVisible(section) {
			n.cancelShortcut()
		}
	}
	if !n.settingsPaneVisible("privacy") && n.privacyRules.View().Started {
		n.privacyRules.Retire()
	}
	if !n.settingsPaneVisible("data") {
		n.profile.CancelSelection()
	}
	if !n.settingsPaneVisible("about") {
		n.updater.CancelConfirmation()
	}
	n.syncBackgroundUpdate()
}

func settingsColumns(width float32) int {
	switch {
	case width >= 1000:
		return 3
	case width >= 700:
		return 2
	default:
		return 1
	}
}

// Reuse each presentation’s font and live opacity binding across all sections.
func (n *nativeMain) settingsForm() *patterns.Form {
	if view := n.settingsUI; view != nil && view.form != nil {
		return view.form
	}
	form := n.desktopStyles().Form()
	if n.settingsUI != nil {
		n.settingsUI.form = form
	}
	return form
}

// Keep input paint local to the mounted settings pane. A font or theme
// change mounts a new pane, while opacity remains a live binding.
func (n *nativeMain) mainInputs() *patterns.Inputs {
	if view := n.settingsUI; view != nil && view.inputs != nil {
		return view.inputs
	}
	inputs := n.desktopStyles().Inputs()
	if n.settingsUI != nil {
		n.settingsUI.inputs = inputs
	}
	return inputs
}

func (n *nativeMain) settingsView(c *ui.Context, surfaceOpacity *int) {
	if n.settingsScroll == nil {
		n.settingsScroll = ui.NewScrollState()
	}
	if n.settingsStackScroll == nil {
		n.settingsStackScroll = ui.NewScrollState()
	}
	if n.settingsSection == "" {
		n.settingsSection = "general"
	}
	view := &nativeSettingsView{section: ui.NewSignal(n.settingsSection), bindings: make(map[uint64]func())}
	n.settingsUI = view
	ui.OnCleanup(func() {
		if n.settingsUI == view {
			n.settingsUI = nil
		}
	})
	const horizontalInset, splitGap = 8, 12
	viewport := c.Size()
	cardWidth := func() float32 {
		width := viewport.Get().Width
		available := min(width-2*horizontalInset, patterns.FormStackMaxWidth)
		switch n.activeLayout().At(width).SettingsMode(width, nativeSplitWidth) {
		case "columns":
			available = min(patterns.FormStackMaxWidth, (width-2*horizontalInset-splitGap)/2)
		case "rail":
			available = width - 2*horizontalInset - splitGap - n.settingsForm().RailWidth()
		}
		if n.preferences["app.show_app_border"] != "false" {
			available -= 2
		}
		return n.settingsForm().ContentWidth(available)
	}
	panes := []nativeSettingsPane{
		{patterns.FormSection{ID: "general", Label: n.text("general_settings", "General")}, func() { n.generalSettings(c) }},
		{patterns.FormSection{ID: "clipboard", Label: n.text("clipboard_settings")}, func() { n.clipboardSettings(c) }},
		{patterns.FormSection{ID: "privacy", Label: n.text("privacy_settings")}, func() { n.privacySettings(c) }},
		{patterns.FormSection{ID: "appearance", Label: n.text("appearance_settings")}, func() {
			n.appearanceSettings(c, cardWidth, surfaceOpacity)
		}},
		{patterns.FormSection{ID: "applications", Label: n.text("default_apps")}, func() { n.defaultAppsSettings(c) }},
		{patterns.FormSection{ID: "data", Label: n.text("data_management")}, func() { n.dataSettings(c) }},
		{patterns.FormSection{ID: "tools", Label: n.text("tools_settings")}, func() { n.toolsSettings(c) }},
		{patterns.FormSection{ID: "about", Label: n.text("about_settings")}, func() { n.aboutSettings(c) }},
	}
	type arrangement struct {
		mode string
		wide bool
	}
	var lastMode string
	ui.DynamicOn(func() arrangement {
		width := viewport.Get().Width
		layout := n.activeLayout()
		return arrangement{layout.At(width).SettingsMode(width, nativeSplitWidth), layout != nil && width >= float32(layout.Breakpoint)}
	}, func(state arrangement) {
		n.beforeSettingsReflow(c, view, lastMode, state.mode)
		lastMode = state.mode
		ordered := slices.Clone(panes)
		if b := n.activeLayout().At(viewport.Peek().Width); b != nil && b.Settings != nil && len(b.Settings.Order) > 0 {
			order := b.Settings.Order
			slices.SortStableFunc(ordered, func(a, b nativeSettingsPane) int { return slices.Index(order, a.ID) - slices.Index(order, b.ID) })
		}
		if state.mode == "rail" {
			// A rail mounted after the narrow accordion starts on its latest
			// section. Initializing a fresh signal avoids writing in a view.
			view.section = ui.NewSignal(n.settingsSection)
			n.settingsSplit(c, ordered, view.section, func() float32 { return viewport.Get().Width })
		} else {
			n.settingsAccordion(c, ordered, state.mode == "columns")
		}
	})
}

// Keep the rail independently scrollable in short windows. Once it reaches
// an edge, a wheel left over the selected heading scrolls the open section.
func (n *nativeMain) settingsWheel(event ui.ScrollEvent, rail *ui.ScrollState) bool {
	if event.Mods != 0 || event.DY == 0 || n.settingsScroll == nil {
		return false
	}
	if rail != nil && ((event.DY > 0 && rail.Y() < rail.MaxY()) || (event.DY < 0 && rail.Y() > 0)) {
		return false
	}
	detail := n.settingsScroll
	y := min(detail.MaxY(), max(float32(0), detail.Y()+event.DY))
	if y == detail.Y() {
		return false
	}
	detail.ScrollTo(detail.X(), y)
	return true
}

func (n *nativeMain) settingsSplit(c *ui.Context, panes []nativeSettingsPane, active *ui.Signal[string], width func() float32) {
	const horizontalInset, splitGap = 8, 12
	ui.Row().Key("settings-split").Style(s.Width(s.Percent(100)), s.Grow(1), s.Shrink(1), s.MinHeight(0),
		s.Align(s.Stretch), s.Gap(splitGap), s.Padding(12, horizontalInset)).Children(func() {
		sections := make([]patterns.FormSection, 0, len(panes))
		for _, pane := range panes {
			sections = append(sections, pane.FormSection)
		}
		rail := ui.NewScrollState()
		ui.ScrollView().TrackScroll(rail).OnScroll(func(event ui.ScrollEvent) bool {
			return n.settingsWheel(event, rail)
		}).Style(s.Shrink(0), s.Height(s.Percent(100)), s.MinHeight(0)).Children(func() {
			n.settingsForm().Rail(c, n.text("native_settings_sections"), active.Get, sections, func(id string) {
				n.settingsSection = id
				active.Set(id)
				if id != "appearance" {
					n.resetOpacityPreviews()
				}
				n.settingsScroll.ScrollTo(0, 0)
				n.retireInactiveSettings()
			})
		})
		ui.DynamicOn(active.Get, func(section string) {
			for _, pane := range panes {
				if pane.ID != section {
					continue
				}
				ui.ScrollView().Key(pane.ID).TrackScroll(n.settingsScroll).
					Style(s.Grow(1), s.MinWidth(0), s.Height(s.Percent(100)), s.MinHeight(0), nativePanelEnter).Children(func() {
					if pane.ID == "data" || pane.ID == "about" {
						n.settingsForm().Section(c, pane.Label, nil, nil, pane.draw)
						return
					}
					n.settingsForm().Section(c, pane.Label, nil, func() int { return settingsColumns(width()) }, pane.draw)
				})
				break
			}
		})
	})
	ui.Box().Key("settings-footer").OnScroll(func(event ui.ScrollEvent) bool {
		return n.settingsWheel(event, nil)
	}).Style(s.Width(s.Percent(100)), s.Padding(0, horizontalInset, 8)).
		Children(func() { n.settingsFooter(c, true) })
}

func (n *nativeMain) settingsAccordion(c *ui.Context, panes []nativeSettingsPane, columns bool) {
	if n.settingsOpen == nil {
		n.settingsOpen = make(map[string]*ui.Signal[bool], len(panes))
	}
	for _, pane := range panes {
		if n.settingsOpen[pane.ID] == nil {
			n.settingsOpen[pane.ID] = ui.NewSignal(pane.ID == n.settingsSection &&
				(pane.ID == "privacy" || pane.ID == "clipboard" && n.macPaste.scroll))
		}
	}
	ui.ScrollView().Key("settings-accordion").TrackScroll(n.settingsStackScroll).
		Style(s.Width(s.Percent(100)), s.Grow(1), s.Shrink(1), s.MinHeight(0), s.Align(s.Center)).Children(func() {
		ui.Column().Style(s.Width(s.Percent(100)), s.Padding(12, 8), s.Gap(12)).Children(func() {
			section := func(pane nativeSettingsPane) {
				open := n.settingsOpen[pane.ID]
				n.settingsForm().Section(c, pane.Label, open, nil, pane.draw)
				mounted := false
				ui.Watch(open.Get, func(value, _ bool) {
					if !mounted {
						mounted = true
						return
					}
					if value {
						n.settingsSection = pane.ID
					} else if pane.ID == "appearance" {
						n.resetOpacityPreviews()
					}
					n.retireInactiveSettings()
				})
			}
			if columns {
				// Each column flows independently. Expanding a long section
				// must not push the entire neighboring column below the fold.
				mid := (len(panes) + 1) / 2
				ui.Row().Style(s.Width(s.Fill), s.Gap(12), s.Align(s.Start)).Children(func() {
					for _, group := range [][]nativeSettingsPane{panes[:mid], panes[mid:]} {
						ui.Column().Style(s.Width(0), s.Grow(1), s.MinWidth(0), s.Gap(12)).Children(func() {
							for _, pane := range group {
								section(pane)
							}
						})
					}
				})
				n.settingsFooter(c, false)
			} else {
				patterns.FormStack(c, func() {
					for _, pane := range panes {
						section(pane)
					}
					n.settingsFooter(c, false)
				})
			}
		})
	})
}

func (n *nativeMain) settingsFooter(c *ui.Context, compact bool) {
	open := func(address string) {
		if err := n.shell.OpenURL(address); err != nil {
			n.notice = n.text("common_error")
		}
	}
	website := func() { open(desktopProjectURL) }
	n.settingsForm().Footer(c, "DezirClip", compact, []patterns.FormCommand{
		{Label: n.text("feedback"), Icon: controls.Glyph("MessageSquare"), Run: func() { open(desktopProjectURL + "/issues") }},
		{Label: n.text("reset_defaults"), Icon: controls.Glyph("RotateCcw"), Disabled: n.settingsResetUnavailable(), Run: n.viewAction(func() {
			if !n.settingsResetUnavailable() {
				n.preferenceController.RequestReset(preferenceScope(n.history.State()))
			}
		})},
	}, []patterns.FormCommand{
		{Label: n.text("official_website"), Run: website},
		{Label: "GitHub", Icon: controls.Glyph("Github"), Run: website},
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
		enabled := nativeSettingsValue(n, func() bool { return n.displayedToggle(setting.key, setting.initial) })
		unavailable := nativeSettingsValue(n, func() bool { return n.preferenceUnavailable(setting.key) })
		n.settingsForm().Toggle(c, enabled, setting.label).Key(setting.key).Disabled(unavailable).
			OnChange(n.viewAction(func() { n.saveSetting(setting.key, strconv.FormatBool(enabled.Peek())) }))
	}
}

func (n *nativeMain) booleanSettingWithHelp(c *ui.Context, key, label, hint string, initial bool) {
	enabled := nativeSettingsValue(n, func() bool { return n.displayedToggle(key, initial) })
	unavailable := nativeSettingsValue(n, func() bool { return n.preferenceUnavailable(key) })
	n.settingsForm().ToggleField(c, patterns.FormRowOptions{}, enabled, label, n.settingsHelpLabel(label), hint, unavailable.Get).
		Key(key).OnChange(n.viewAction(func() { n.saveSetting(key, strconv.FormatBool(enabled.Peek())) }))
}

func (n *nativeMain) settingEnabled(key string, initial bool) bool {
	if setting, ok := n.preferences[key]; ok {
		return setting == "true"
	}
	return initial
}

func (n *nativeMain) generalSettings(c *ui.Context) {
	n.loginSettings(c)
	const trayKey = "app.hide_tray_icon"
	hideTray := nativeSettingsValue(n, func() bool { return n.displayedToggle(trayKey, false) })
	trayUnavailable := nativeSettingsValue(n, func() bool { return n.preferenceUnavailable(trayKey) })
	n.settingsForm().ToggleField(c, patterns.FormRowOptions{}, hideTray, n.text("hide_tray_icon"), "", "", trayUnavailable.Get).Key(trayKey).
		OnChange(n.viewAction(func() {
			hide := hideTray.Peek()
			n.savePreference(trayKey, strconv.FormatBool(hide), 4*time.Second, func(ctx context.Context, epoch uint64) error {
				return n.shell.SetTrayVisible(ctx, !hide, epoch)
			}, nil)
		}))
	if platform.NativeWayland() {
		n.waylandQuitSetting(c)
		n.platformHint("wayland-startup", n.text("wayland_startup_hint"))
	}
	if dockingAvailable() {
		n.booleanSettingWithHelp(c, "app.edge_docking", n.text("edge_docking"), n.text("edge_docking_hint"), false)
	} else if platform.NativeWayland() {
		n.platformHint("wayland-dock", n.text("wayland_dock_unavailable"))
	}
	if !platform.NativeWayland() || (platform.IsLayerShell(n.window) && platform.SupportsLayerPointerProbe()) {
		n.booleanSettingWithHelp(c, "app.follow_mouse", n.text("follow_mouse"), "", true)
	} else {
		n.platformHint("wayland-follow", n.text("wayland_follow_unavailable"))
	}
	n.idleSettings(c)
	n.soundSettings(c)
	if !platform.NativeWayland() {
		n.booleanSettingWithHelp(c, protocol.SettingSilentStart, n.text(protocol.SettingSilentStartLabel), n.text("silent_start_hint"), protocol.SettingSilentStartSeedDefault)
	}
	n.booleanSettingWithHelp(c, "app.show_search_box", n.text("show_search_box"), n.text("show_search_box_hint"), true)
	n.booleanSettingWithHelp(c, "app.show_scroll_top_button", n.text("scroll_top_button"), n.text("scroll_top_button_hint"), true)
	n.booleanSettingWithHelp(c, "app.emoji_panel_enabled", n.text("emoji_panel_enabled"), n.text("emoji_panel_enabled_hint"), false)
	n.booleanSettingWithHelp(c, "app.tag_manager_enabled", n.text("tag_manager_enabled"), n.text("tag_manager_enabled_hint"), true)
	n.booleanSettingWithHelp(c, protocol.SettingArrowKeySelection, n.text(protocol.SettingArrowKeySelectionLabel), n.text("arrow_key_selection_hint"), protocol.SettingArrowKeySelectionSeedDefault)
	const previewKey = "app.preview_keyboard_enabled"
	preview := nativeSettingsValue(n, func() bool { return n.displayedToggle(previewKey, false) })
	previewUnavailable := nativeSettingsValue(n, func() bool {
		return n.preferenceBusy(previewKey) || !n.displayedToggle(protocol.SettingArrowKeySelection, protocol.SettingArrowKeySelectionSeedDefault)
	})
	label := n.text("preview_keyboard_enabled")
	n.settingsForm().ToggleField(c, patterns.FormRowOptions{Detail: true}, preview, label, n.settingsHelpLabel(label), n.text("preview_keyboard_enabled_hint"), previewUnavailable.Get).
		Key(previewKey).OnChange(n.viewAction(func() { n.saveSetting(previewKey, strconv.FormatBool(preview.Peek())) }))
	if runtime.GOOS == "windows" {
		n.adminRestartSetting(c)
	}
}

func (n *nativeMain) platformHint(key, message string) {
	ui.Text(message).Key(key).Style(s.TextColor(s.Palette.TextMuted), s.Wrap(true), s.ColumnSpan(-1), s.MinWidth(0))
}

// The launcher can reopen the window even on desktops that lack a tray.
func (n *nativeMain) waylandQuitSetting(c *ui.Context) {
	label := n.text("wayland_background")
	unavailable := nativeSettingsValue(n, func() bool { return n.mutating || n.session == nil })
	n.settingsForm().Row(c, patterns.FormRowOptions{}).Key("wayland-quit").Children(func() {
		n.settingsForm().InlineLabel(c, label, n.settingsHelpLabel(label), n.text("wayland_background_hint"))
		n.settingsForm().Action(c, n.text("wayland_quit"), nil, unavailable.Peek()).Disabled(unavailable).OnClick(n.viewAction(func() {
			n.mutating = true
			window := n.window
			go func() {
				err := n.shell.resident.send(context.Background(), residentRequest{Operation: "quit-wayland"}, 4*time.Second)
				if err != nil {
					window.Update(func() {
						if window != n.window || window.IsDestroyed() {
							return
						}
						n.mutating = false
						n.notice = n.text("wayland_quit_failed")
						n.syncNativeView()
					})
				}
			}()
		}))
	})
}

func (n *nativeMain) adminRestartSetting(c *ui.Context) {
	label := n.text("restart_as_admin")
	unavailable := nativeSettingsValue(n, func() bool { return n.session == nil || n.history.State().ServiceInstanceId == "" || n.mutating })
	failed := nativeSettingsValue(n, func() bool { return n.adminRestartFailed })
	n.settingsForm().Row(c, patterns.FormRowOptions{}).Key("restart-as-admin").Children(func() {
		n.settingsForm().InlineLabel(c, label, n.settingsHelpLabel(label), n.text("restart_as_admin_hint"))
		n.settingsForm().Action(c, n.text("restart"), nil, unavailable.Peek()).Disabled(unavailable).OnClick(n.viewAction(func() {
			n.restartingAdmin, n.mutating, n.adminRestartFailed = true, true, false
			window := n.window
			go func() {
				err := n.shell.RestartAsAdmin(context.Background())
				window.Update(func() {
					n.restartingAdmin, n.mutating, n.adminRestartFailed = false, false, err != nil
					n.syncNativeView()
				})
			}()
		}))
	})
	ui.Show(failed, func() {
		ui.Text(n.text("native_restart_as_admin_failed")).Key("restart-as-admin-error").
			Style(s.TextColor(s.Palette.Danger), nativeSettingReveal)
	})
}

func (n *nativeMain) idleSettings(c *ui.Context) {
	const enabled = "app.idle_destroy_enabled"
	n.booleanSettingWithHelp(c, enabled, n.text("idle_destroy_enabled"), n.text("idle_destroy_enabled_hint"), false)
	open := nativeSettingsValue(n, func() bool { return n.displayedToggle(enabled, false) })
	ui.Show(open, func() {
		n.numberSetting(c, "app.idle_destroy_seconds", n.text("idle_destroy_seconds"), n.text("idle_destroy_seconds_hint"),
			defaultIdleSeconds, minIdleSeconds, maxIdleSeconds)
	})
}

func (n *nativeMain) soundSettings(c *ui.Context) {
	const enabled = "app.sound_enabled"
	n.booleanSettingWithHelp(c, enabled, n.text("sound_effects"), "", false)
	open := nativeSettingsValue(n, func() bool { return n.displayedToggle(enabled, false) })
	ui.Show(open, func() {
		volume := nativeRangeSetting{key: "app.sound_volume", unit: "%", maximum: 100, fallback: 70}
		n.rangeSetting(c, volume, n.text("sound_volume"), "", volume.value(n.preferences))
		const key = "app.sound_paste_enabled"
		ui.Column().Key("paste-sound-detail").Style(s.MinWidth(0), nativeSettingReveal).Children(func() {
			n.booleanSettingWithHelp(c, key, n.text("paste_sound"), "", true)
		})
	})
}

func (n *nativeMain) clipboardSettings(c *ui.Context) {
	if platform.NativeWayland() {
		n.gnomeSettings(c)
	}
	n.retentionSettings(c)
	n.booleanSettingWithHelp(c, "app.deduplicate", n.text("merge_duplicates", "Merge duplicate entries"), n.text("merge_duplicates_hint"), true)
	n.booleanSettings(c, nativeBooleanSetting{protocol.SettingCaptureFiles, n.text(protocol.SettingCaptureFilesLabel, "Capture copied files"), protocol.SettingCaptureFilesSeedDefault})
	n.booleanSettingWithHelp(c, "app.capture_rich_text", n.text("capture_rich_text"), n.text("capture_rich_text_hint"), false)
	if runtime.GOOS == "darwin" {
		n.globalShortcutSettings(c)
		n.shortcutSetting(c, "app.search_hotkey", n.text("search_hotkey_label"), "Alt+F")
		n.shortcutSetting(c, "app.rich_paste_hotkey", n.text("rich_paste_hotkey_label"), "Ctrl+Shift+Z")
		n.sequentialSettings(c)
		n.pasteMethodSetting(c)
		n.macPastePermissionRow(c)
		n.booleanSettingWithHelp(c, "app.delete_after_paste", n.text("delete_after_paste"), "", false)
		n.booleanSettingWithHelp(c, "app.move_to_top_after_paste", n.text("move_to_top_after_paste"), n.text("move_to_top_after_paste_hint"), true)
		return
	}
	n.showShortcutRecorders(func() {
		n.shortcutSetting(c, "app.search_hotkey", n.text("search_hotkey_label"), "Alt+F")
	})
	if platform.NativeWayland() {
		n.platformHint("manual-paste-hint", n.text("wayland_manual_paste_hint"))
		n.platformHint("wayland-paste-limits", n.text("wayland_paste_limits"))
	} else {
		n.shortcutSetting(c, "app.rich_paste_hotkey", n.text("rich_paste_hotkey_label"), "Ctrl+Shift+Z")
		n.booleanSettingWithHelp(c, "app.delete_after_paste", n.text("delete_after_paste", "Delete entries after pasting"), "", false)
		n.booleanSettingWithHelp(c, "app.move_to_top_after_paste", n.text("move_to_top_after_paste", "Move pasted entries to top"), n.text("move_to_top_after_paste_hint"), true)
	}
	n.pasteMethodSetting(c)
	n.sequentialSettings(c)
	n.globalShortcutSettings(c)
}

func (n *nativeMain) privacySettings(c *ui.Context) {
	n.drawPrivacySession(c)
	n.drawPrivacyRules(c)
	n.booleanSettingWithHelp(c, "app.privacy_protection", n.text("privacy_protection"), n.text("privacy_protection_hint"), true)
	n.drawPrivacyDetection(c)
}

func (n *nativeMain) appearanceSettings(c *ui.Context, width func() float32, surfaceOpacity *int) {
	n.settingsForm().Row(c, patterns.FormRowOptions{Stacked: true}).Key("theme").Style(s.ColumnSpan(-1)).Children(func() {
		n.themeSettings(c, width)
	})
	if n.themeUnavailable() {
		n.platformHint("theme-unavailable", n.text("native_theme_unavailable"))
	}
	n.settingChoices(c, "app.color_mode", n.text("color_mode", "Color mode"), "system", []controls.RadioOption{
		{Value: "system", Label: n.text("mode_system")}, {Value: "light", Label: n.text("mode_light")}, {Value: "dark", Label: n.text("mode_dark")},
	})
	n.settingChoices(c, "app.language", n.text("language"), "system", []controls.RadioOption{
		{Value: "system", Label: n.text("language_system")},
		{Value: "zh", Label: "简体"}, {Value: "tw", Label: "繁體"}, {Value: "en", Label: "English"},
	})
	n.booleanSettingWithHelp(c, "app.show_app_border", n.text("show_app_border", "Show window border"), n.text("show_app_border_hint"), true)
	if runtime.GOOS == "windows" && n.windowFrame().Kind == windowappearance.LiquidGlass && windowappearance.Available(windowappearance.LiquidGlass) {
		n.booleanSettingWithHelp(c, protocol.SettingGlassRefraction, n.text("glass_refraction"), n.text("glass_refraction_hint"), protocol.SettingGlassRefractionSeedDefault)
	}
	n.booleanSettingWithHelp(c, "app.compact_mode", n.text("compact_mode", "Compact history"), n.text("compact_mode_hint"), false)
	n.typographySettings(c)
	previewOpacity := opacityPreference(n.preferences["app.preview_opacity"])
	n.rangeSetting(c, nativePreviewOpacity, n.text("preview_opacity"), n.text("preview_opacity_hint"), previewOpacity)
	n.backgroundSettings(c)
	if surfaceOpacity == nil {
		return
	}
	drawOpacity := func() { *surfaceOpacity = n.drawSurfaceOpacity(c, *surfaceOpacity) }
	if active := n.importedTheme; active != nil && active.skin != nil {
		system := active.skin.UsesWindowTint(n.mode) || windowappearance.Active(n.window, n.windowFrame().Kind)
		// Do not remount an active slider on each opacity or animation frame.
		available := ui.NewMemo(func() bool {
			prefs := c.Preferences()
			return !prefs.ReduceTransparency && !prefs.HighContrast &&
				(system || n.presentation != nil && n.presentation.surface.Get().bitmap != nil)
		})
		ui.Show(available.Get, drawOpacity)
		ui.Show(func() bool { return !available.Get() }, func() {
			n.platformHint("theme-opaque", n.text("native_theme_solid_fallback"))
		})
		return
	}
	drawOpacity()
}

func (n *nativeMain) drawSurfaceOpacity(c *ui.Context, displayed int) int {
	saved := opacityPreference(n.preferences["app.surface_opacity"])
	return n.rangeSetting(c, nativeSurfaceOpacity, n.text("surface_opacity", "Surface opacity"), "", saved)
}

func (n *nativeMain) resetOpacityPreviews() {
	n.surfaceOpacityDraft, n.background.opacityDraft = nil, nil
}

func (n *nativeMain) settingChoices(c *ui.Context, key, label, fallback string, options []controls.RadioOption) {
	row := n.settingsForm().Row(c, patterns.FormRowOptions{Stacked: true, Last: key == "app.language"}).Key(key)
	switch key {
	case nativeQuickPasteLayout.Key, "app.quick_paste_full_sectors", "app.quick_paste_half_sectors":
		row.Style(nativeSettingReveal)
	}
	row.Children(func() {
		n.settingsForm().Label(c, label).Style(s.MarginBottom(8))
		value := nativeSettingsValue(n, func() string {
			if value := n.displayedSetting(key, fallback); value != "" {
				return value
			}
			return fallback
		})
		disabled := nativeSettingsValue(n, func() bool { return n.preferenceUnavailable(key) })
		request := func(value string) { n.viewAction(func() { n.saveSetting(key, value) })() }
		if recipe := n.portableOnlyKit(); recipe != nil {
			portableSettingChoices(c, *recipe, value, label, options, disabled.Get, request)
			return
		}
		n.settingsForm().Choices(c, label, value.Get, options, false, disabled.Get, request)
	})
}

func portableSettingChoices(c *ui.Context, kit controls.Kit, value *ui.Signal[string], label string,
	options []controls.RadioOption, disabled func() bool, request func(string)) {
	kit.RadioGroup(c, value, controls.RadioGroupOptions{
		Label: label, Options: options, OnChange: func() { request(value.Peek()) },
	}).Disabled(disabled).Style(s.MinWidth(0), s.MaxWidth(s.Percent(100)))
}

func (n *nativeMain) settingsHelpLabel(label string) string {
	return n.text("settings_help") + ": " + label
}

var nativeQuickPasteLayout = protocol.QuickPasteLayoutSetting()

func (n *nativeMain) quickPasteUsesSectors() bool {
	layout := n.displayedSetting(nativeQuickPasteLayout.Key, "list")
	return layout == "ring" || layout == "single-ring"
}

func (n *nativeMain) toolsSettings(c *ui.Context) {
	n.settingsForm().Row(c, patterns.FormRowOptions{}).Style(s.MinHeight(34), s.ColumnSpan(-1)).Children(func() {
		n.settingsForm().Label(c, n.text("capture_settings")).Style(s.Wrap(true))
	})
	hint := nativeSettingsValue(n, n.screenshotSettingsHint)
	ui.Show(func() bool { return hint.Get() == "" }, func() {
		n.screenshotSettings(c)
	}, func() {
		ui.Text(hint).Key("screenshot-capability").Style(s.TextColor(s.Palette.TextMuted), s.ColumnSpan(-1))
	})
	n.quickPasteSettings(c)
	n.booleanSettingWithHelp(c, "app.ocr_enabled", n.text("ocr_enabled"), n.text("ocr_enabled_hint"), true)
	n.drawOCREngine(c)
	if runtime.GOOS != "darwin" {
		n.cliSettings(c)
	} else {
		n.platformHint("mac-tools", n.text("mac_tools_hint"))
	}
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

var captureIcon = controls.Glyph("Camera")

func (n *nativeMain) screenshotSettings(c *ui.Context) {
	n.panelCheckbox(c, "screenshot", "app.screenshot_enabled",
		n.text("screenshot_enabled"), n.text("screenshot_enabled_hint"))
	if platform.NativeWayland() {
		n.platformHint("screenshot-portal", n.text("wayland_portal_scope"))
	}
	enabled := nativeSettingsValue(n, func() bool { return n.nativePanelDetailsVisible("app.screenshot_enabled") })
	ui.Show(enabled, func() {
		n.showShortcutRecorders(func() {
			n.shortcutSetting(c, "app.screenshot_hotkey", n.text("screenshot_hotkey"), "Ctrl+Shift+A")
			n.shortcutSetting(c, "app.screenshot_full_hotkey", n.text("screenshot_full_hotkey"), "Ctrl+Shift+F")
		}, func() {
			hint := strings.NewReplacer("{full}", "dezirclip-mygo --"+screenshotActivation,
				"{region}", "dezirclip-mygo --"+regionScreenshotActivation).
				Replace(n.text("wayland_screenshot_launchers"))
			ui.Text(hint).Key("screenshot-launchers").Style(s.TextColor(s.Palette.TextMuted), s.ColumnSpan(-1))
		})
		disabled := nativeSettingsValue(n, func() bool {
			return n.preferenceUnavailable("app.screenshot_enabled") || !n.settingEnabled("app.screenshot_enabled", true) || n.screenshot.Busy()
		})
		if runtime.GOOS == "darwin" {
			n.macScreenPermissionRow(c)
		}
		message := nativeSettingsValue(n, n.screenshotError)
		ui.Column().Key("capture-now").Style(s.ColumnSpan(-1), nativeSettingReveal).Children(func() {
			ui.Dynamic(func() {
				n.settingsForm().CommandRow(c, n.text("capture_now"), message.Get(), []patterns.FormCommand{
					{Label: n.text("capture_region_now"), Icon: captureIcon, Disabled: disabled.Get(), Run: n.viewAction(func() { n.captureScreenshot(false) })},
					{Label: n.text("capture_full_now"), Icon: captureIcon, Disabled: disabled.Get(), Run: n.viewAction(func() { n.captureScreenshot(true) })},
				})
			})
		})
	})
}

func (n *nativeMain) quickPasteSettings(c *ui.Context) {
	n.panelCheckbox(c, "quick-paste", "app.quick_paste_enabled",
		n.text("quick_paste_enabled"), n.text("quick_paste_enabled_hint"))
	enabled := nativeSettingsValue(n, func() bool { return n.nativePanelDetailsVisible("app.quick_paste_enabled") })
	ui.Show(enabled, func() {
		n.showShortcutRecorders(func() {
			n.shortcutSetting(c, "app.quick_paste_hotkey", n.text("quick_paste_hotkey_label"), "Alt+C")
		}, func() {
			hint := strings.ReplaceAll(n.text("wayland_quick_paste_launcher"), "{command}", "dezirclip-mygo --"+quickPasteActivation)
			ui.Text(hint).Key("quick-paste-launcher").Style(s.TextColor(s.Palette.TextMuted), s.ColumnSpan(-1))
		})
		if platform.NativeWayland() || runtime.GOOS == "darwin" {
			n.settingsForm().Actions(c, func() {
				unavailable := nativeSettingsValue(n, func() bool { return n.preferenceUnavailable("app.quick_paste_enabled") })
				n.settingsForm().Action(c, n.text("open_quick_paste"), nil, unavailable.Peek()).Key("open-quick-paste").
					Disabled(unavailable).
					OnClick(func() {
						if n.session != nil {
							go func(session context.Context) {
								if err := n.shell.ShowQuickPaste(session); err != nil {
									n.update(session, func() { n.notice = n.text("quick_paste_open_failed") })
								}
							}(n.session)
						}
					})
			})
		}
		layoutChoices := make([]controls.RadioOption, 0, len(nativeQuickPasteLayout.Values))
		for _, value := range nativeQuickPasteLayout.Values {
			layoutChoices = append(layoutChoices, controls.RadioOption{Value: value, Label: n.text(nativeQuickPasteLayout.OptionLabelKeys[value])})
		}
		n.settingChoices(c, nativeQuickPasteLayout.Key, n.text(nativeQuickPasteLayout.LabelKey), "list", layoutChoices)
		ring := nativeSettingsValue(n, n.quickPasteUsesSectors)
		ui.Show(ring, func() {
			options := make([]controls.RadioOption, 0, 10)
			for count := 3; count <= 12; count++ {
				value := strconv.Itoa(count)
				options = append(options, controls.RadioOption{Value: value, Label: value})
			}
			n.settingChoices(c, "app.quick_paste_full_sectors", n.text("quick_paste_full_sectors"), "8", options)
			if !platform.NativeWayland() || platform.SupportsLayerOutput() {
				n.settingChoices(c, "app.quick_paste_half_sectors", n.text("quick_paste_half_sectors"), "5", options[:6])
			} else {
				n.platformHint("quick-paste-half-ring", n.text("wayland_half_ring_unavailable"))
			}
		})
		if !platform.NativeWayland() {
			ui.Column().Key("quick-paste-renderer").Style(s.MinWidth(0), nativeSettingReveal).Children(func() {
				n.settingsForm().Row(c, patterns.FormRowOptions{Detail: true}).Children(func() {
					n.settingsForm().DetailLabel(c, n.text("quick_paste_renderer"))
					ui.Text("MyGo Native").Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
				})
			})
		}
	})
}

func (n *nativeMain) nativePanelDetailsVisible(key string) bool {
	// The resident acknowledges enabling the panel after registering its shortcuts.
	return n.settingEnabled(key, true) && n.displayedToggle(key, true)
}

func (n *nativeMain) panelCheckbox(c *ui.Context, id, key, label, hint string) {
	enabled := nativeSettingsValue(n, func() bool { return n.displayedToggle(key, true) })
	disabled := nativeSettingsValue(n, func() bool { return n.preferenceUnavailable(key) || n.screenshot.Busy() })
	n.settingsForm().ToggleField(c, patterns.FormRowOptions{}, enabled, label, n.settingsHelpLabel(label), hint, disabled.Get).
		Key(key).OnChange(n.viewAction(func() {
		active := enabled.Peek()
		n.savePreference(key, strconv.FormatBool(active), 4*time.Second, func(ctx context.Context, epoch uint64) error {
			return n.shell.SetNativePanelEnabled(ctx, id, active, epoch)
		}, nil)
	}))
}

func (n *nativeMain) screenshotError() string {
	if !n.screenshot.Failed() {
		return ""
	}
	if runtime.GOOS == "darwin" {
		return n.text("mac_capture_failed")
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
