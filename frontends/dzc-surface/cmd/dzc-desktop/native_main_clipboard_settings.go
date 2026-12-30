package main

import (
	"context"
	"github.com/MoeForge/moego/json"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/pastemethod"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/internal/desktop/platform"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/controls"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/patterns"
	nativerecipes "github.com/qiyuanhuakai/deziro-ui/packages/ui-presets/recipes/native"
)

const nativePasteMethodKey = "app.paste_method"

func (l *Library) pasteMethods(ctx context.Context) ([]string, error) {
	var report protocol.CapabilityReport
	if err := l.owner.DesktopCall(ctx, protocol.MethodCapabilities, protocol.EmptyParams{}, "CapabilityReport", &report); err != nil {
		return nil, err
	}
	var options struct {
		Methods []string `json:"paste_options"`
	}
	if err := json.Unmarshal(report.Platform, &options); err != nil {
		return nil, err
	}
	return options.Methods, nil
}

func (n *nativeMain) refreshPasteOptions() {
	if n.session == nil || n.library == nil || n.library.owner == nil {
		return
	}
	n.pasteProbe++
	session, library, probe := n.session, n.library, n.pasteProbe
	if runtime.GOOS == "darwin" {
		n.macPaste.access = macPasteChecking
		n.syncSettingsView()
	}
	go func() {
		ctx, stop := context.WithTimeout(session, 4*time.Second)
		defer stop()
		methods, err := library.pasteMethods(ctx)
		n.updateIfChanged(session, func() bool {
			if n.pasteProbe != probe || n.library != library {
				return false
			}
			if runtime.GOOS == "darwin" {
				n.macPaste.observe(methods, err)
			} else if err != nil {
				return false
			}
			n.pasteOptions = strings.Join(methods, ",")
			return true
		})
	}()
}

func (n *nativeMain) pasteMethodSetting(c *ui.Context) {
	type selection struct {
		value, caps string
		locked      bool
	}
	current := nativeSettingsValue(n, func() selection {
		return selection{n.displayedSetting(nativePasteMethodKey, "auto"), n.pasteOptions, n.preferenceUnavailable(nativePasteMethodKey)}
	})
	kit := n.mainInputs()
	apps, refresh := n.runningPasteApps(c)
	ui.DynamicOn(current.Get, func(state selection) {
		settings := pastemethod.Parse(state.value)
		caps := strings.Split(state.caps, ",")
		has := func(value string) bool { return slices.Contains(caps, value) }
		save := n.viewAction
		commit := func(value string) {
			if value != "" && value != state.value && !state.locked && current.Peek() == state {
				n.saveSetting(nativePasteMethodKey, value)
				n.syncSettingsView()
			}
		}
		row := func(label, hint string, body func()) {
			n.settingsForm().Row(c, patterns.FormRowOptions{}).Key(label).Style(s.ColumnSpan(-1)).Children(func() {
				n.settingsForm().InlineLabel(c, label, n.settingsHelpLabel(label), hint)
				body()
			})
		}
		option := func(key, label string) patterns.SelectOption { return patterns.SelectOption{Value: key, Label: label} }
		choose := func(label, hint, value string, options []patterns.SelectOption) {
			row(label, hint, func() {
				draft := ui.NewSignal(value)
				ui.Watch(draft.Get, func(next, _ string) {
					if next != value {
						if next == "custom" {
							next = "custom:Ctrl+Shift+V"
						}
						commit(settings.WithMethod(next))
					}
				})
				kit.Select(c, draft, label, options, state.locked)
			})
		}
		field := func(label, hint, initial string, accept func(string)) {
			row(label, hint, func() {
				draft := ui.NewSignal(initial)
				kit.TextField(c, draft, label).OnSubmit(save(func() {
					text := strings.TrimSpace(draft.Peek())
					if text != "" && !strings.ContainsAny(text, ";=") {
						accept(text)
					}
				})).Style(s.Width(165)).Disabled(func() bool { return state.locked })
			})
		}
		options := []patterns.SelectOption{option("auto", n.text("paste_auto"))}
		if has("shortcut") {
			options = append(options, option("shortcut", n.text("paste_shortcut")))
		}
		if has("keyboard") || has("direct") {
			options = append(options, option("text_insert", n.text("paste_text")))
		}
		if has("special") {
			options = append(options, option("special", n.text("paste_special")))
		}
		choose(n.text("paste_method"), n.text("paste_method_hint"), settings.Strategy(), options)
		if !slices.ContainsFunc(options, func(o patterns.SelectOption) bool { return o.Value == settings.Strategy() }) {
			ui.Text(n.text("paste_unavailable")).Style(s.Wrap(true), s.ColumnSpan(-1))
		} else if settings.Strategy() == "shortcut" {
			value := settings.Method
			if strings.HasPrefix(value, "custom:") {
				value = "custom"
			}
			choose(n.text("paste_keys"), "", value, []patterns.SelectOption{
				option("shortcut", n.text("paste_default")), option("ctrl_v", n.text("paste_method_ctrl_v")),
				option("shift_insert", n.text("paste_method_shift_insert")), option("ctrl_shift_v", "Ctrl+Shift+V"), option("custom", n.text("paste_custom")),
			})
			if value == "custom" {
				field(n.text("paste_custom_keys"), n.text("paste_custom_hint"), strings.TrimPrefix(settings.Method, "custom:"), func(text string) { commit(settings.WithMethod("custom:" + text)) })
			}
		} else if settings.Strategy() == "text_insert" {
			value := settings.Method
			if strings.HasPrefix(value, "keyboard:") {
				value = "keyboard:10"
			}
			modes := []patterns.SelectOption{option("text_insert", n.text("paste_choose"))}
			if has("keyboard") {
				modes = append(modes, option("keyboard:10", n.text("paste_keyboard")))
			}
			if has("direct") {
				modes = append(modes, option("direct", n.text("paste_direct")))
			}
			choose(n.text("paste_input"), "", value, modes)
			if value == "keyboard:10" && has("keyboard") {
				interval, _ := strconv.Atoi(strings.TrimPrefix(settings.Method, "keyboard:"))
				draft := ui.NewSignal(float64(interval))
				label := n.text("paste_interval")
				row(label, "", func() {
					ui.Text(func() string { return strconv.Itoa(int(draft.Get())) + " ms" })
					dragging := false
					apply := save(func() { commit(settings.WithMethod("keyboard:" + strconv.Itoa(int(draft.Peek())))) })
					kit.Slider(draft, 1, 100, 1, label).Style(s.Width(130)).Disabled(func() bool { return state.locked }).
						OnPress(func(down bool) {
							dragging = down
							if !down {
								apply()
							}
						}).OnChange(func() {
						if !dragging {
							apply()
						}
					})
				})
			}
		}
		n.pasteApplicationSetting(c, apps, refresh, state.locked, func(id string) {
			commit(settings.Rule(id, false))
		})
		for _, rule := range settings.Rules {
			name, method, _ := strings.Cut(rule, "=")
			row(name, method, func() {
				kit.Button(c, controls.CommandOptions{Label: n.text("paste_remove")}).OnClick(save(func() { commit(settings.Rule(name, true)) }))
			})
		}
	})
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
	view := n.settingsUI
	draft := ui.NewSignal(saved.Peek())
	if view != nil && view.reflow != nil && view.reflow.key == key && view.reflow.number != nil {
		draft = view.reflow.number
	}
	initial := true
	ui.Watch(saved.Get, func(value, _ string) {
		if !initial {
			draft.Set(value)
		}
		initial = false
	})
	editor := &settingsEditor{key: key, section: "clipboard", number: draft}
	if key == "app.idle_destroy_seconds" {
		editor.section = "general"
	}
	commit := func(value string) {
		if editor.retiring {
			return
		}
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
		var input *ui.TextInputElement
		if recipe := n.portableOnlyKit(); recipe != nil {
			input = recipe.CommitField(c, draft, controls.FieldOptions{Label: label}, busy.Get, commit)
			input.Style(s.TextAlign(s.End))
		} else if n.importedTheme == nil {
			input = controls.CommitNumberField(c, draft, controls.NumberFieldOptions{
				Label: label, Appearance: nativerecipes.NumberField(n.themeBase(), n.mode),
				InterfaceFont:  nativeInterfaceFont(n.preferences),
				SurfaceOpacity: n.controlSurfaceOpacity,
			}, busy.Get, commit)
		} else {
			input = controls.BindFieldCommit(c, n.mainInputs().NumberField(c, draft, label), draft, busy.Get, commit)
		}
		input.Style(s.Width(112))
		editor.node = input.Element
		editor.selection = input.TextSelection
		editor.selectText = func(start, end int) { input.SetTextSelection(start, end) }
		view.bindEditor(c, editor)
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
