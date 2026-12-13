package main

import (
	"context"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/pastemethod"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/internal/desktop/application"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/internal/desktop/platform"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/controls"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/patterns"
	nativerecipes "github.com/qiyuanhuakai/deziro-ui/packages/ui-presets/recipes/native"
)

const nativePasteMethodKey = "app.paste_method"

func (n *nativeMain) pasteMethodSetting(c *ui.Context) {
	options := []patterns.SelectOption{
		{Value: "shift_insert", Label: n.text("paste_method_shift_insert")},
		{Value: "ctrl_v", Label: n.text("paste_method_ctrl_v")},
	}
	if runtime.GOOS == "windows" {
		options = append(options, patterns.SelectOption{Value: pastemethod.GameMode, Label: n.text("paste_method_game_mode")})
	}
	type selection struct {
		value  string
		locked bool
	}
	current := nativeSettingsValue(n, func() selection {
		value := n.displayedSetting(nativePasteMethodKey, "shift_insert")
		if value != "ctrl_v" && !(runtime.GOOS == "windows" && value == pastemethod.GameMode) {
			value = "shift_insert"
		}
		return selection{value, n.preferenceUnavailable(nativePasteMethodKey)}
	})
	label := n.text("paste_method")
	kit := n.mainInputs()
	n.settingsForm().Row(c, patterns.FormRowOptions{}).Children(func() {
		n.settingsForm().InlineLabel(c, label, n.settingsHelpLabel(label), n.text("paste_method_hint"))
		ui.DynamicOn(current.Get, func(state selection) {
			// The select writes its signal before game-mode elevation can be confirmed.
			// Only display the controller's pending or acknowledged preference.
			draft := ui.NewSignal(state.value)
			ui.Watch(draft.Get, func(value, _ string) {
				if value == state.value || state.locked || state != current.Peek() {
					return
				}
				draft.Set(state.value)
				if value == pastemethod.GameMode {
					n.enableGameMode(state.value)
				} else {
					n.saveSetting(nativePasteMethodKey, value)
				}
				n.syncSettingsView()
			})
			kit.Select(c, draft, label, options, state.locked)
		})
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
	enabled := nativeSettingsValue(n, func() bool { return n.displayedToggle(setting, false) })
	ui.Show(enabled, func() {
		n.queueCountVisible = true
		ui.OnCleanup(func() { n.queueCountVisible = false })
		n.queueCount.Bind(n.history.State())
		queue := nativeSettingsValue(n, n.queueCount.View)
		ready := nativeSettingsValue(n, func() bool { return n.settingEnabled(setting, false) })
		busy := nativeSettingsValue(n, func() bool { return n.mutating })
		ui.Effect(func() {
			if ready.Get() && queue.Get().NeedsRead {
				c.Post(n.loadQueueCount)
			}
		})
		kit := n.mainInputs()
		ui.Dynamic(func() {
			current := queue.Get()
			switch {
			case current.Failed:
				ui.Column().Style(s.ColumnSpan(-1), s.Gap(6), nativeSettingReveal).Children(func() {
					ui.Text(n.text("sequential_paste_queue_read_failed")).Style(s.TextColor(s.Palette.Danger), s.Wrap(true))
					kit.Button(c, controls.CommandOptions{Label: n.text("common_retry")}).Disabled(busy.Get).
						OnClick(n.loadQueueCount)
				})
			case current.Count > 0:
				n.settingsForm().Row(c, patterns.FormRowOptions{}).
					Style(s.ColumnSpan(-1), nativeSettingReveal).Children(func() {
					label := strings.ReplaceAll(n.text("sequential_paste_queue_count"), "{count}", strconv.FormatUint(uint64(current.Count), 10))
					n.settingsForm().Label(c, label).Style(s.Grow(1), s.Wrap(true))
					kit.Button(c, controls.CommandOptions{
						Label: n.text("sequential_paste_clear_queue")}).Disabled(func() bool { return busy.Get() || !queue.Get().CanClear }).OnClick(n.viewAction(n.clearNativePasteQueue))
				})
			}
			if current.ClearFailed {
				ui.Text(n.text("sequential_paste_queue_clear_failed")).
					Style(s.TextColor(s.Palette.Danger), s.Wrap(true), s.ColumnSpan(-1), nativeSettingReveal)
			}
		})
		n.showShortcutRecorders(func() {
			n.shortcutSetting(c, "app.sequential_hotkey", n.text("sequential_paste_hotkey_label"), "Alt+V")
		}, func() {
			command := "dezirclip-mygo --" + sequentialPasteActivation
			hint := strings.ReplaceAll(n.text("wayland_sequential_paste_launcher"), "{command}", command)
			ui.Text(hint).Style(s.TextColor(s.Palette.TextMuted), s.Wrap(true), s.ColumnSpan(-1))
		})
	})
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
	persistent := nativeSettingsValue(n, func() bool { return n.displayedToggle("app.persistent", false) })
	ui.Show(persistent, func() {
		ui.Column().Style(s.MinWidth(0), nativeSettingReveal).Children(func() {
			n.booleanSettingWithHelp(c, protocol.SettingPersistentLimitEnabled, n.text(protocol.SettingPersistentLimitEnabledLabel, "Limit stored clipboard entries"), n.text("persistent_limit_enabled_hint"), protocol.SettingPersistentLimitEnabledSeedDefault)
		})
		limited := nativeSettingsValue(n, func() bool {
			return n.displayedToggle(protocol.SettingPersistentLimitEnabled, protocol.SettingPersistentLimitEnabledSeedDefault)
		})
		ui.Show(limited, func() {
			n.numberSetting(c, protocol.SettingPersistentLimit, n.text(protocol.SettingPersistentLimitLabel), n.text("persistent_limit_hint"),
				protocol.SettingPersistentLimitSeedDefault, protocol.SettingPersistentLimitMinimum, protocol.SettingPersistentLimitMaximum)
		})
	})
}

func (n *nativeMain) numberSetting(c *ui.Context, key, label, hint string, fallback, minimum, maximum int) {
	saved := nativeSettingsValue(n, func() string {
		if value := n.preferences[key]; value != "" {
			return value
		}
		return strconv.Itoa(fallback)
	})
	busy := nativeSettingsValue(n, func() bool { return n.preferenceBusy(key) })
	draft := ui.NewSignal(saved.Peek())
	ui.Watch(saved.Get, func(value, _ string) { draft.Set(value) })
	commit := func(value string) {
		previous := saved.Peek()
		limit, valid := nativeBoundedNumber(value, minimum, maximum)
		if !valid || limit == previous || n.preferenceUnavailable(key) {
			draft.Set(previous)
			return
		}
		draft.Set(limit)
		n.savePreference(key, limit, 4*time.Second, func(ctx context.Context, epoch uint64) error {
			return n.library.SetSetting(ctx, key, limit, epoch)
		}, func(err error) {
			if err != nil && draft.Peek() == limit {
				draft.Set(saved.Peek())
			}
		})
		n.syncSettingsView()
	}
	n.settingsForm().Row(c, patterns.FormRowOptions{Detail: key == "app.idle_destroy_seconds"}).
		Style(nativeSettingReveal).Children(func() {
		n.settingsForm().InlineLabel(c, label, n.settingsHelpLabel(label), hint)
		if recipe := n.portableThemeKit(); recipe != nil {
			recipe.CommitField(c, draft, controls.FieldOptions{Label: label}, busy.Get, commit).
				Style(s.Width(112), s.TextAlign(s.End))
			return
		}
		if n.importedTheme == nil {
			controls.CommitNumberField(c, draft, controls.NumberFieldOptions{
				Label: label, Appearance: nativerecipes.NumberField(n.themeBase(), n.mode),
				InterfaceFont:  nativeInterfaceFont(n.preferences),
				SurfaceOpacity: n.controlSurfaceOpacity,
			}, busy.Get, commit).Style(s.Width(112))
			return
		}
		controls.BindFieldCommit(c, n.mainInputs().NumberField(c, draft, label), draft, busy.Get, commit).Style(s.Width(112))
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
