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
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/shortcutsettings"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/winv"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/internal/desktop/platform"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/patterns"
)

type nativeShortcutForm struct {
	received  bool
	key       string
	open      bool
	listening bool
	manual    bool
	typed     *ui.Signal[string]
	cancel    context.CancelFunc
	captured  chan string
}

type nativeShortcutInput struct {
	form   *nativeShortcutForm
	manual bool
}

func (n *nativeMain) shortcutAvailable() bool {
	return n.shortcutRecorderSupported() && n.session != nil && n.history.State().ServiceInstanceId != "" && !n.mutating &&
		n.shortcut == nil && !n.shortcutSave.Pending() && n.privacyDialog == nil && n.backup == nil && !n.winV.Changing()
}

func (n *nativeMain) shortcutRecorderSupported() bool {
	return !platform.NativeWayland() || n.waylandPlatform.HasWaylandShortcutPortal()
}

func (n *nativeMain) showShortcutRecorders(recorders func(), fallback ...func()) {
	if platform.NativeWayland() {
		supported := nativeSettingsValue(n, n.shortcutRecorderSupported)
		ui.Show(supported, recorders, fallback...)
		return
	}
	recorders()
}

func (n *nativeMain) shortcutValue(key, fallback string) string {
	if key == mainShortcutSetting && runtime.GOOS == "windows" && n.preferences[winv.Setting] == "true" {
		// Keep the restored takeover visible (and in subsequent edits) even
		// when upgrading from a client that only persisted the preference.
		status := n.winV.View(n.winVScope())
		if !status.Known || status.Enabled {
			return winv.WithBinding(n.preferences[key], true, matchesWinV)
		}
	}
	if value, stored := n.preferences[key]; stored {
		return value
	}
	return fallback
}

// Keep stored accelerators portable. Only the keycaps use Mac notation.
func shortcutKeycaps(value, platformName string) string {
	if platformName != "darwin" {
		return value
	}
	parts := strings.Split(value, "+")
	for i, key := range parts[:len(parts)-1] {
		switch strings.ToLower(strings.TrimSpace(key)) {
		case "super", "cmd", "command", "meta", "win", "windows":
			parts[i] = "⌘"
		case "alt", "option":
			parts[i] = "⌥"
		case "ctrl", "control":
			parts[i] = "⌃"
		case "shift":
			parts[i] = "⇧"
		}
	}
	return strings.Join(parts, "+")
}

func (n *nativeMain) globalShortcutSettings(c *ui.Context) {
	n.showShortcutRecorders(func() { n.globalShortcutRecorders(c) }, func() {
		hint := strings.NewReplacer("{show}", "dezirclip-mygo --show", "{search}", "dezirclip-mygo --search").
			Replace(n.text("wayland_main_shortcut_launchers"))
		ui.Text(hint).Key("system-shortcuts").Style(s.TextColor(s.Palette.TextMuted), s.Wrap(true), s.ColumnSpan(-1))
	})
}

func (n *nativeMain) shortcutAssignment(key, chord string) string {
	if chord == "" || chord == "MouseMiddle" {
		return ""
	}
	if n.shortcutRegistered != nil {
		if !n.shortcutRegistered(key, chord) {
			return strings.ReplaceAll(n.text("mac_shortcut_unavailable"), "{key}", shortcutKeycaps(chord, "darwin"))
		}
		return ""
	}
	if n.shortcutBindings == nil {
		return ""
	}
	actual := n.shortcutBindings[chord]
	if actual == "" {
		actual = n.shortcutBindings[mygoShortcutName(chord)]
	}
	if actual == "" {
		return strings.ReplaceAll(n.text("wayland_shortcut_unconfirmed"), "{key}", chord)
	}
	if mainShortcutName(actual) == chord {
		return ""
	}
	return strings.NewReplacer("{key}", chord, "{actual}", actual).Replace(n.text("wayland_shortcut_assigned"))
}

func (n *nativeMain) shortcutAssignmentHint(key, fallback string) {
	if !platform.NativeWayland() && runtime.GOOS != "darwin" {
		return
	}
	message := nativeSettingsValue(n, func() string {
		var hints []string
		for _, chord := range nativeMainChords(n.shortcutValue(key, fallback)) {
			if hint := n.shortcutAssignment(key, chord); hint != "" {
				hints = append(hints, hint)
			}
		}
		return strings.Join(hints, "\n")
	})
	ui.DynamicOn(message.Get, func(text string) {
		if text != "" {
			n.platformHint(key+"-binding", text)
		}
	})
}

func (n *nativeMain) globalShortcutRecorders(c *ui.Context) {
	label := n.text("global_hotkey")
	keys := n.settingsForm().Shortcuts("")
	saved := nativeSettingsValue(n, func() string { return n.shortcutValue(mainShortcutSetting, "") })
	canRemoveWinV := nativeSettingsValue(n, func() bool { return n.canRemoveMainShortcut("Super+V") })
	disabled := nativeSettingsValue(n, func() bool { return !n.shortcutAvailable() })
	bindings := func() []string { return nativeMainChords(saved.Get()) }
	display := func() []string {
		chords := bindings()
		for i, chord := range chords {
			chords[i] = shortcutKeycaps(chord, runtime.GOOS)
		}
		return chords
	}
	ui.Column().Key(mainShortcutSetting).Style(s.ColumnSpan(-1)).Children(func() {
		keys.ListEditor(c, label, func() {
			n.shortcutBinding(c, keys, mainShortcutSetting, "+ "+label, "+ "+label, func() string { return "" }, disabled.Get)
		}, func() {
			n.shortcutControls(c, mainShortcutSetting)
			keys.List(c, patterns.ShortcutListOptions{
				ReadValues: display, Placeholder: n.text("not_set"), RemoveLabel: n.text("delete"),
				DisabledWhen: disabled.Get, CanRemove: func(chord string) bool {
					canRemoveWinV.Get()
					return len(bindings()) > 1 && n.canRemoveMainShortcut(mainShortcutName(chord))
				},
				OnRemove: func(chord string) {
					updated := slices.DeleteFunc(bindings(), func(value string) bool { return value == mainShortcutName(chord) })
					n.saveNativeShortcut(mainShortcutSetting, strings.Join(updated, "\n"))
					n.syncSettingsView()
				},
			})
			message := nativeSettingsValue(n, func() string { return n.shortcutFeedback(mainShortcutSetting) })
			ui.DynamicOn(message.Get, func(text string) { keys.Error(c, text) })
		})
		n.shortcutAssignmentHint(mainShortcutSetting, "")
		if platform.NativeWayland() {
			ui.Show(func() bool { return slices.Contains(bindings(), "MouseMiddle") }, func() {
				ui.Text(n.text("wayland_middle_shortcut_unavailable")).Key("wayland-middle-shortcut").
					Style(s.TextColor(s.Palette.TextMuted), s.Wrap(true))
			})
		} else if runtime.GOOS == "darwin" {
			n.platformHint("mac-middle-shortcut", n.text("mac_middle_unavailable"))
		}
	})
	n.winVSettings(c)
}

func (n *nativeMain) shortcutSetting(c *ui.Context, key, label, fallback string) {
	n.shortcutSettingWithOptions(c, key, label, fallback, patterns.ShortcutRowOptions{})
}

func (n *nativeMain) shortcutSettingWithOptions(c *ui.Context, key, label, fallback string, options patterns.ShortcutRowOptions) {
	value := nativeSettingsValue(n, func() string { return n.shortcutValue(key, fallback) })
	disabled := nativeSettingsValue(n, func() bool { return !n.shortcutAvailable() })
	message := nativeSettingsValue(n, func() string { return n.shortcutFeedback(key) })
	options.DisabledWhen = disabled.Get
	options.ErrorText = message.Get
	options.CanClear = func() bool { return value.Get() != "" }
	keys := n.settingsForm().Shortcuts("")
	row := ui.Column().Key(key).Style(s.MinWidth(0))
	switch key {
	case "app.screenshot_hotkey", "app.screenshot_full_hotkey", "app.quick_paste_hotkey", "app.sequential_hotkey":
		row.Style(nativeSettingReveal)
	}
	row.Children(func() {
		keys.Row(c, label, options, func() {
			n.shortcutBinding(c, keys, key, label, n.text("not_set"), value.Get, disabled.Get)
		})
		n.shortcutControls(c, key)
		n.shortcutAssignmentHint(key, fallback)
	})
}

func (n *nativeMain) openShortcut(key string) {
	if !n.shortcutAvailable() || n.window == nil {
		return
	}
	n.focusForInteraction()
	if !platform.WindowFocused(n.window) {
		return
	}
	n.shortcutErrKey, n.shortcutErrText = "", ""
	session, state := n.session, n.history.State()
	lifetime, cancel := context.WithTimeout(session, 45*time.Second)
	form := &nativeShortcutForm{
		key: key, open: true, typed: ui.NewSignal(""), cancel: cancel, captured: make(chan string, 1),
	}
	n.shortcut = form
	go n.recordNativeShortcut(session, lifetime, state, form)
}

func (n *nativeMain) recordNativeShortcut(session, lifetime context.Context, state protocol.RuntimeState, form *nativeShortcutForm) {
	chord, err := shortcutsettings.Record(lifetime, func(enabled bool) error {
		return n.shell.changeRecordingMode(context.Background(), enabled, state.PrivacyEpoch)
	}, func(ctx context.Context) string {
		n.update(session, func() {
			if n.shortcut == form && form.open && lifetime.Err() == nil {
				form.listening = true
				n.installShortcutInput()
			}
		})
		return n.waitForNativeShortcut(ctx, form.captured)
	})
	n.finishNativeShortcut(session, lifetime, form, chord, err)
}

func (n *nativeMain) waitForNativeShortcut(ctx context.Context, captured <-chan string) string {
	// X11 focus events can precede the window manager's update of
	// _NET_ACTIVE_WINDOW. Recheck only during recording.
	focus := time.NewTicker(120 * time.Millisecond)
	defer focus.Stop()
	for {
		select {
		case chord := <-captured:
			return chord
		case <-ctx.Done():
			return ""
		case <-focus.C:
			if !platform.WindowFocused(n.window) {
				return ""
			}
		}
	}
}

func (n *nativeMain) finishNativeShortcut(session, lifetime context.Context, form *nativeShortcutForm, chord string, err error) {
	n.window.Update(func() {
		if n.window.IsDestroyed() || n.shortcut != form {
			return
		}
		cancelled := lifetime.Err() != nil || !form.open || n.session != session
		form.cancel()
		n.shortcut = nil
		defer n.syncNativeView()
		if cancelled || !platform.WindowFocused(n.window) {
			return
		}
		if err != nil {
			n.reportShortcutError(form.key, n.shortcutError(err))
			return
		}
		if chord != "" {
			n.applyRecordedShortcut(form.key, chord)
		}
	})
}

func (n *nativeMain) cancelShortcut() {
	if form := n.shortcut; form != nil {
		form.open, form.listening = false, false
		form.cancel()
	}
}

func (n *nativeMain) receiveShortcut(event recordingEvent) {
	if form := n.shortcut; form != nil && form.open {
		if event.Cancelled {
			n.cancelShortcut()
			n.syncNativeView()
		} else if !form.manual {
			n.captureNativeShortcut(form, event.Hotkey)
		}
	}
}

func (n *nativeMain) captureNativeShortcut(form *nativeShortcutForm, chord string) {
	if n.shortcut == form && form.open && form.listening && chord != "" {
		if !platform.WindowFocused(n.window) {
			n.cancelShortcut()
			return
		}
		form.listening, form.received = false, true
		form.captured <- chord
	}
}

func (n *nativeMain) shortcutInput(key string) nativeShortcutInput {
	form := n.shortcut
	if form == nil || form.key != key || !form.open {
		return nativeShortcutInput{}
	}
	return nativeShortcutInput{form: form, manual: form.manual}
}

func (n *nativeMain) shortcutBinding(c *ui.Context, keys patterns.Shortcuts, key, label, placeholder string, value func() string, disabled func() bool) {
	input := nativeSettingsValue(n, func() nativeShortcutInput { return n.shortcutInput(key) })
	ui.DynamicOn(input.Get, func(current nativeShortcutInput) {
		form := current.form
		switch {
		case form == nil:
			keys.Binding(c, patterns.ShortcutBindingOptions{
				Label: label, Placeholder: placeholder, Value: func() string { return shortcutKeycaps(value(), runtime.GOOS) }, Disabled: disabled,
			}).Tooltip(n.text("hotkey_click_hint")).OnClick(n.viewAction(func() { n.openShortcut(key) }))
		case current.manual:
			n.drawTypedShortcut(c, n.mainInputs(), form)
		default:
			listening := nativeSettingsValue(n, func() bool { return form.listening })
			ui.DynamicOn(listening.Get, func(ready bool) {
				status := n.text("common_loading")
				if ready {
					status = n.text("waiting_for_input")
				}
				field := keys.Binding(c, patterns.ShortcutBindingOptions{Label: label, Placeholder: status, Recording: func() bool { return true }}).
					Tooltip(n.text("hotkey_recording_esc"))
				n.recordShortcutInput(field, form)
				c.Post(func() { field.Focus() })
			})
		}
	})
}

func (n *nativeMain) shortcutControls(c *ui.Context, key string) {
	input := nativeSettingsValue(n, func() nativeShortcutInput { return n.shortcutInput(key) })
	ui.DynamicOn(input.Get, func(current nativeShortcutInput) {
		form := current.form
		if form == nil {
			return
		}
		listening := nativeSettingsValue(n, func() bool { return form.listening })
		ui.Row().Key("shortcut-recording-controls").
			Style(s.Width(s.Fill), s.Gap(6), s.Wrap(true), s.Justify(s.End), nativeSettingReveal).Children(func() {
			mode := n.text("native_shortcut_type")
			if current.manual {
				mode = n.text("native_shortcut_record")
				n.settingsForm().Action(c, n.text("common_save"), nil, false).
					Disabled(func() bool { return !listening.Get() || typedShortcutChord(form.typed.Get()) == "" }).
					OnClick(n.viewAction(func() { n.captureNativeShortcut(form, typedShortcutChord(form.typed.Peek())) }))
			}
			n.settingsForm().Action(c, mode, nil, false).Disabled(func() bool { return !listening.Get() }).
				OnClick(n.viewAction(func() { form.manual = !form.manual }))
			n.settingsForm().Action(c, n.text("common_cancel"), nil, false).
				OnClick(n.viewAction(n.cancelShortcut))
		})
	})
}

func (n *nativeMain) shortcutFeedback(key string) string {
	if n.shortcutErrKey == key {
		return n.shortcutErrText
	}
	return ""
}

func (n *nativeMain) reportShortcutError(key, message string) {
	n.shortcutErrKey, n.shortcutErrText = key, message
}

func (n *nativeMain) recordShortcutInput(field ui.Element, form *nativeShortcutForm) {
	field.OnKey(func(event ui.KeyEvent) bool {
		if event.Key == ui.KeyEscape && event.Mods == 0 {
			n.cancelShortcut()
		} else if !event.Repeat {
			n.captureNativeShortcut(form, nativeShortcutChord(event.Key, event.Mods))
		}
		n.syncSettingsView()
		return true
	})
	field.OnPointer(func(event ui.PointerEvent) {
		if event.Kind == ui.PointerPress && event.Button == 2 && event.Mods == 0 && form.key == mainShortcutSetting {
			if runtime.GOOS == "darwin" || platform.NativeWayland() {
				n.applyRecordedShortcut(form.key, "MouseMiddle")
				n.syncSettingsView()
				return
			}
			n.captureNativeShortcut(form, "MouseMiddle")
			n.syncSettingsView()
		}
	})
}

func (n *nativeMain) drawTypedShortcut(c *ui.Context, kit *patterns.Inputs, form *nativeShortcutForm) {
	field := kit.TextField(c, form.typed, n.text("native_shortcut_input"))
	field.Style(s.MinWidth(136)).OnKey(func(event ui.KeyEvent) bool {
		if event.Key != ui.KeyEscape || event.Mods != 0 {
			return false
		}
		n.cancelShortcut()
		n.syncSettingsView()
		return true
	})
	field.Placeholder("Ctrl+Alt+K").OnSubmit(n.viewAction(func() {
		n.captureNativeShortcut(form, typedShortcutChord(form.typed.Peek()))
	}))
	c.Post(func() { field.Focus() })
}

func typedShortcutChord(value string) string {
	if len(value) > 128 || strings.ContainsAny(value, "\r\n\x00") {
		return ""
	}
	return mainShortcutName(value)
}

func nativeShortcutChord(key ui.Key, mods ui.Modifiers) string {
	var name string
	switch {
	case key >= ui.KeyA && key <= ui.KeyZ:
		name = string(rune('A' + key - ui.KeyA))
	case key >= ui.Key0 && key <= ui.Key9:
		name = string(rune('0' + key - ui.Key0))
	case key >= ui.KeyF1 && key <= ui.KeyF12:
		name = "F" + strconv.Itoa(int(key-ui.KeyF1)+1)
	default:
		name = map[ui.Key]string{
			ui.KeyEnter: "Enter", ui.KeyBackspace: "Backspace", ui.KeyTab: "Tab", ui.KeySpace: "Space",
			ui.KeyDelete: "Delete", ui.KeyInsert: "Insert", ui.KeyHome: "Home", ui.KeyEnd: "End",
			ui.KeyPageUp: "PageUp", ui.KeyPageDown: "PageDown", ui.KeyLeft: "Left", ui.KeyRight: "Right",
			ui.KeyUp: "Up", ui.KeyDown: "Down", ui.KeyEscape: "Escape",
			ui.KeyBackquote: "Backquote", ui.KeyMinus: "Minus", ui.KeyEqual: "Equal",
			ui.KeyBracketLeft: "BracketLeft", ui.KeyBracketRight: "BracketRight", ui.KeyBackslash: "Backslash",
			ui.KeySemicolon: "Semicolon", ui.KeyQuote: "Quote", ui.KeyComma: "Comma", ui.KeyPeriod: "Period",
			ui.KeySlash: "Slash", ui.KeyContextMenu: "ContextMenu",
		}[key]
	}
	if name == "" || (name == "Escape" && mods == 0) {
		return ""
	}
	return shortcutChord(name, mods)
}

func shortcutChord(name string, mods ui.Modifiers) string {
	var keys []string
	for _, modifier := range []struct {
		code ui.Modifiers
		name string
	}{{ui.Ctrl, "Ctrl"}, {ui.Alt, "Alt"}, {ui.Shift, "Shift"}, {ui.Super, "Super"}} {
		if mods&modifier.code != 0 {
			keys = append(keys, modifier.name)
		}
	}
	return strings.Join(append(keys, name), "+")
}

func (n *nativeMain) applyRecordedShortcut(key, recorded string) {
	chord := mainShortcutName(recorded)
	if chord == "MouseMiddle" && (key != mainShortcutSetting || platform.NativeWayland() || runtime.GOOS == "darwin") {
		message := n.text("hotkey_unavailable")
		if runtime.GOOS == "darwin" {
			message = n.text("mac_middle_unavailable")
		}
		n.reportShortcutError(key, message)
		return
	}
	if key != mainShortcutSetting {
		if chord != mainShortcutName(n.shortcutValue(key, "")) {
			n.saveNativeShortcut(key, chord)
		}
		return
	}
	chords := nativeMainChords(n.shortcutValue(key, ""))
	if slices.Contains(chords, chord) {
		n.reportShortcutError(key, n.text("hotkey_unavailable"))
		return
	}
	n.saveNativeShortcut(key, strings.Join(append(chords, chord), "\n"))
}

func (n *nativeMain) shortcutError(err error) string {
	reason := strings.ToLower(err.Error())
	if strings.Contains(reason, "busy") || strings.Contains(reason, "already") ||
		strings.Contains(reason, "conflict") || strings.Contains(reason, "in use") {
		return n.text("privacy_hotkey_busy")
	}
	return n.text("hotkey_unavailable")
}

type nativeShortcutPorts struct {
	*DesktopShell
	*Library
}

func (p nativeShortcutPorts) SetPrivacyHotkey(ctx context.Context, key string) (string, error) {
	if p.resident.local != nil {
		return mainShortcutName(key), p.resident.send(ctx, residentRequest{Operation: "privacy-hotkey", Hotkey: key}, 6*time.Second)
	}
	return p.Library.SetPrivacyHotkey(ctx, key)
}

func (n *nativeMain) saveNativeShortcut(key, value string) {
	if !n.shortcutAvailable() {
		return
	}
	session := n.session
	write := n.shortcutSave.Begin(preferenceScope(n.history.State()), key, value)
	if write == nil {
		return
	}
	ports := nativeShortcutPorts{DesktopShell: n.shell, Library: n.library}
	n.shortcutErrKey, n.shortcutErrText = "", ""
	go func() {
		ctx, cancel := context.WithTimeout(session, 15*time.Second)
		defer cancel()
		saved, err := write.Save(ctx, ports)
		n.updateIfChanged(session, func() bool {
			wasPending := n.shortcutSave.Pending()
			resetWasDisabled := n.showSettings && n.settingsResetUnavailable()
			if !n.shortcutSave.Finish(write, preferenceScope(n.history.State())) {
				return n.showSettings && wasPending && !n.shortcutSave.Pending()
			}
			if err != nil {
				n.reportShortcutError(key, n.shortcutError(err))
			} else {
				n.cancelShortcut()
				n.applySavedSetting(key, saved)
			}
			n.refreshViewSettings()
			return n.preferenceVisible(key) || resetWasDisabled != (n.showSettings && n.settingsResetUnavailable())
		})
	}()
}
