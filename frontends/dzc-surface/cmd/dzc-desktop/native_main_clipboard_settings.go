package main

import (
	"context"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/pastemethod"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/internal/desktop/application"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/internal/desktop/platform"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/uikit"
)

const nativePasteMethodKey = "app.paste_method"

func (n *nativeMain) pasteMethodSetting(c *ui.Context, kit uikit.Kit) {
	options := []uikit.SelectOption{
		{Value: "shift_insert", Label: n.text("paste_method_shift_insert")},
		{Value: "ctrl_v", Label: n.text("paste_method_ctrl_v")},
	}
	saved := n.displayedSetting(nativePasteMethodKey, "shift_insert")
	if runtime.GOOS == "windows" {
		options = append(options, uikit.SelectOption{Value: pastemethod.GameMode, Label: n.text("paste_method_game_mode")})
	}
	// X11 uses the Shift+Insert path for the Windows game-mode setting.
	if saved == "" || runtime.GOOS != "windows" && saved == pastemethod.GameMode {
		saved = "shift_insert"
	}
	selected, label := saved, n.text("paste_method")
	kit.SettingsField(c.Key(nativePasteMethodKey), uikit.SettingsFieldOptions{}).Children(func() {
		kit.SettingsInlineLabel(c, label, n.settingsHelpLabel(label), n.text("paste_method_hint"))
		if kit.Select(c, &selected, label, options, n.preferenceUnavailable(nativePasteMethodKey)).Changed() && selected != saved {
			if selected == pastemethod.GameMode {
				n.enableGameMode(saved)
			} else {
				n.saveSetting(nativePasteMethodKey, selected)
			}
		}
	})
}

func (n *nativeMain) enableGameMode(previous string) {
	if n.preferenceUnavailable(nativePasteMethodKey) {
		return
	}
	state := n.history.State()
	scope := pastemethod.Scope{ServiceInstanceId: state.ServiceInstanceId, ExpectedEpoch: state.PrivacyEpoch}
	n.mutating, n.notice = true, ""
	session, window, language, library := n.session, n.window, n.language(), n.library
	go func() {
		changed, err := pastemethod.EnableGameMode(session, context.Background(), scope, previous, pastemethod.Effects{
			IsAdmin: func(ctx context.Context) (bool, error) {
				ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
				defer cancel()
				return application.IsWindowsAdmin(ctx, library.owner)
			},
			Confirm: func() (bool, error) {
				endDialog := n.shell.beginNativeDialog(window)
				defer endDialog()
				result, err := mygo.Dialog.Message(mygo.MessageOptions{
					Parent: window, Title: language.text("admin_required"),
					Message: language.text("game_mode_admin_required"), Type: mygo.MessageWarning,
					Buttons:       []string{language.text("common_confirm"), language.text("common_cancel")},
					DefaultButton: 1, CancelButton: 1,
				})
				return result.Button == 0, err
			},
			Save: func(ctx context.Context, scope pastemethod.Scope, value string) error {
				ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
				defer cancel()
				return library.setSettingOwned(ctx, nativePasteMethodKey, value, scope)
			},
			Restart: func() error { return n.shell.RestartAsAdmin(context.Background()) },
			ReadBack: func(ctx context.Context) (pastemethod.Scope, string, error) {
				return readGameModeSetting(ctx, library)
			},
		})
		n.update(session, func() {
			n.mutating = false
			current := n.history.State()
			if current.ServiceInstanceId != scope.ServiceInstanceId || current.PrivacyEpoch != scope.ExpectedEpoch {
				return
			}
			if changed && err == nil {
				n.applySavedSetting(nativePasteMethodKey, pastemethod.GameMode)
				n.readViewSettings()
			} else if err != nil {
				n.refreshViewSettings()
			}
			if err != nil {
				n.notice = n.text("native_setting_save_failed")
			}
		})
	}()
}

func readGameModeSetting(ctx context.Context, library *Library) (pastemethod.Scope, string, error) {
	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	status, err := library.Status(ctx)
	if err != nil {
		return pastemethod.Scope{}, "", err
	}
	state := status.State
	current, err := library.reader().PreferenceValues(ctx, state)
	return pastemethod.Scope{ServiceInstanceId: state.ServiceInstanceId, ExpectedEpoch: state.PrivacyEpoch}, current[nativePasteMethodKey], err
}

func (n *nativeMain) loadQueueCount() {
	if n.session == nil {
		return
	}
	n.queueCount.Bind(n.history.State())
	read := n.queueCount.BeginRead()
	if read == nil {
		return
	}
	session := n.session
	go func() {
		ctx, cancel := context.WithTimeout(session, 4*time.Second)
		defer cancel()
		status, err := n.library.PasteQueueStatusOwned(ctx, read.Params)
		n.updateIfChanged(session, func() bool {
			return n.queueCount.FinishRead(read, status, err) && n.queueCountVisible
		})
	}()
}

func (n *nativeMain) sequentialSettings(c *ui.Context) {
	const setting = "app.sequential_mode"
	hint := n.text("sequential_paste_mode_hint")
	if platform.NativeWayland() {
		hint = n.text("wayland_sequential_paste_hint")
	}
	n.booleanSettingWithHelp(c, setting, n.text("sequential_paste_mode"), hint, false)
	if !n.displayedToggle(setting, false) {
		return
	}
	n.queueCountVisible = true
	n.queueCount.Bind(n.history.State())
	queue := n.queueCount.View()
	if n.settingEnabled(setting, false) && queue.NeedsRead {
		n.loadQueueCount()
	}
	switch {
	case queue.Failed:
		ui.Column(c.Key("sequential-queue-error")).ColumnSpan(-1).Gap(6).Transition(nativeSettingReveal).Children(func() {
			ui.Text(c, n.text("sequential_paste_queue_read_failed")).TextColor(c.Theme().Danger).Wrap()
			if n.mainKit().Button(c, uikit.ButtonOptions{Label: n.text("common_retry"), Disabled: n.mutating}).Clicked() {
				n.loadQueueCount()
			}
		})
	case queue.Count > 0:
		kit := n.mainKit()
		kit.SettingsField(c.Key("sequential-queue"), uikit.SettingsFieldOptions{}).
			ColumnSpan(-1).Transition(nativeSettingReveal).Children(func() {
			label := strings.ReplaceAll(n.text("sequential_paste_queue_count"), "{count}", strconv.FormatUint(uint64(queue.Count), 10))
			kit.SettingsLabel(c, label).Grow(1).Wrap()
			if kit.Button(c, uikit.ButtonOptions{
				Label: n.text("sequential_paste_clear_queue"), Disabled: n.mutating || !queue.CanClear,
			}).Clicked() {
				n.clearNativePasteQueue()
			}
		})
	}
	if queue.ClearFailed {
		ui.Text(c.Key("sequential-queue-clear-error"), n.text("sequential_paste_queue_clear_failed")).
			TextColor(c.Theme().Danger).Wrap().ColumnSpan(-1).Transition(nativeSettingReveal)
	}
	if platform.NativeWayland() && !n.shortcutRecorderSupported() {
		command := "dezirclip-mygo --" + sequentialPasteActivation
		hint := strings.ReplaceAll(n.text("wayland_sequential_paste_launcher"), "{command}", command)
		ui.Text(c.Key("sequential-paste-launcher"), hint).TextColor(c.Theme().TextMuted).Wrap().ColumnSpan(-1)
	} else {
		n.shortcutSetting(c, "app.sequential_hotkey", n.text("sequential_paste_hotkey_label"), "Alt+V")
	}
}

func (n *nativeMain) clearNativePasteQueue() {
	if n.session == nil || n.mutating {
		return
	}
	n.queueCount.Bind(n.history.State())
	clear := n.queueCount.BeginClear()
	if clear == nil {
		return
	}
	session := n.session
	go func() {
		ctx, cancel := context.WithTimeout(session, 4*time.Second)
		defer cancel()
		err := n.library.ClearPasteQueueOwned(ctx, clear.Params)
		n.updateIfChanged(session, func() bool {
			return n.queueCount.FinishClear(clear, err) && n.showSettings
		})
	}()
}

func (n *nativeMain) retentionSettings(c *ui.Context) {
	n.booleanSettingWithHelp(c, "app.persistent", n.text("persistent_storage", "Keep clipboard history"), n.text("persistent_storage_hint"), false)
	if !n.displayedToggle("app.persistent", false) {
		return
	}
	ui.Column(c.Key("persistent-limit-toggle")).MinWidth(0).Transition(nativeSettingReveal).Children(func() {
		n.booleanSettingWithHelp(c, protocol.SettingPersistentLimitEnabled, n.text(protocol.SettingPersistentLimitEnabledLabel, "Limit stored clipboard entries"), n.text("persistent_limit_enabled_hint"), protocol.SettingPersistentLimitEnabledSeedDefault)
	})
	if !n.displayedToggle(protocol.SettingPersistentLimitEnabled, protocol.SettingPersistentLimitEnabledSeedDefault) {
		return
	}
	n.numberSetting(c, protocol.SettingPersistentLimit, n.text(protocol.SettingPersistentLimitLabel), n.text("persistent_limit_hint"),
		protocol.SettingPersistentLimitSeedDefault, protocol.SettingPersistentLimitMinimum, protocol.SettingPersistentLimitMaximum)
}

func (n *nativeMain) numberSetting(c *ui.Context, key, label, hint string, fallback, minimum, maximum int) {
	saved := n.preferences[key]
	if saved == "" {
		saved = strconv.Itoa(fallback)
	}
	type limitDraft struct {
		value, saved string
	}
	kit := n.mainKit()
	row := kit.SettingsField(c.Key(key), uikit.SettingsFieldOptions{Detail: key == "app.idle_destroy_seconds"}).Transition(nativeSettingReveal)
	draft := ui.Local(row, key, func() limitDraft { return limitDraft{value: saved, saved: saved} })
	if draft.saved != saved {
		draft.value, draft.saved = saved, saved
	}
	row.Children(func() {
		kit.SettingsInlineLabel(c, label, n.settingsHelpLabel(label), hint)
		// Keep the text and focus while saving. An unrelated frame must not
		// submit the same input again or replace a new edit with an older value.
		input, committed := kit.SettingsNumberField(c, &draft.value, label, n.preferenceBusy(key))
		input.Width(112)
		if !committed {
			return
		}
		limit, valid := nativeBoundedNumber(draft.value, minimum, maximum)
		if !valid || limit == saved || n.preferenceUnavailable(key) {
			draft.value = saved
			return
		}
		draft.value = limit
		n.savePreference(key, limit, 4*time.Second, func(ctx context.Context, epoch uint64) error {
			return n.library.SetSetting(ctx, key, limit, epoch)
		}, func(err error) {
			if err != nil && draft.value == limit {
				draft.value = saved
			}
		})
	})
}

func nativeBoundedNumber(value string, minimum, maximum int) (string, bool) {
	raw := strings.TrimSpace(value)
	if raw == "" {
		return "", false
	}
	for _, digit := range raw {
		if digit < '0' || digit > '9' {
			return "", false
		}
	}
	number, err := strconv.ParseUint(raw, 10, 64)
	if err != nil || number > uint64(maximum) {
		return strconv.Itoa(maximum), true
	}
	return strconv.Itoa(max(minimum, int(number))), true
}
