package main

import (
	"encoding/json"
	"testing"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/controls"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-presets/recipes"
)

func TestNativePortableSettingsChoicesRetainStateWhileSaving(t *testing.T) {
	t.Setenv("WAYLAND_DISPLAY", "")
	t.Setenv("WAYLAND_SOCKET", "")
	t.Setenv("XDG_SESSION_TYPE", "x11")
	raw, err := recipes.Read("macos")
	if err != nil {
		t.Fatal(err)
	}
	recipe := json.RawMessage(raw)
	catalog, err := json.Marshal([]protocol.DesktopThemePackage{{
		Format: "dezirclip-theme", Version: 2, Id: "settings-choice-test",
		Name: "Settings choices test", Base: "macos", Recipe: &recipe,
	}})
	if err != nil {
		t.Fatal(err)
	}
	n := nativeMain{session: t.Context(), showSettings: true, settingsSection: "tools"}
	n.configured(map[string]string{
		"app.theme": "custom:settings-choice-test", "app.portable_themes": string(catalog),
		"app.color_mode": "light", "app.language": "en", nativeQuickPasteLayout.Key: "list",
		"app.quick_paste_enabled": "true",
	})
	setHistoryInstance(&n.history, "fixture")

	mounts := 0
	view := ui.NewTester(func() {
		mounts++
		c := ui.Current()
		n.settingsUI = &nativeSettingsView{section: ui.NewSignal(n.settingsSection), bindings: make(map[uint64]func())}
		n.applyWindowTheme(c, n.preset().Tokens())
		ui.Column().Style(style.Width(style.Fill), style.Padding(8), style.Gap(4)).Children(func() {
			n.settingChoices(c, "app.color_mode", n.text("color_mode"), "system", []controls.RadioOption{
				{Value: "system", Label: n.text("mode_system")}, {Value: "light", Label: n.text("mode_light")},
				{Value: "dark", Label: n.text("mode_dark")},
			})
			n.settingChoices(c, "app.language", n.text("language"), string(n.language()), []controls.RadioOption{
				{Value: "zh", Label: "简体"}, {Value: "tw", Label: "繁體"}, {Value: "en", Label: "English"},
			})
			n.quickPasteSettings(c)
		})
	}, 260, 650)
	radio := func(label string) ui.AccessInfo {
		t.Helper()
		choice, found := view.AccessByRole(ui.RoleRadio, label)
		if !found || choice.Offscreen || choice.Bounds.X < 0 || choice.Bounds.X+choice.Bounds.W > 260 {
			t.Fatalf("radio %q is unreachable: %+v", label, choice)
		}
		return choice
	}
	layoutLabel := func(layout string) string { return n.text(nativeQuickPasteLayout.OptionLabelKeys[layout]) }
	scope := preferenceScope(n.history.State())
	if !radio(n.text("mode_light")).Checked || !radio("English").Checked || !radio(layoutLabel("list")).Checked {
		t.Fatal("portable choices did not expose the acknowledged settings")
	}
	if err := view.Focus("English"); err != nil {
		t.Fatal(err)
	}
	color := n.preferenceController.BeginWrite(scope, "app.color_mode", "dark")
	ring := n.preferenceController.BeginWrite(scope, nativeQuickPasteLayout.Key, "ring")
	if color == nil || ring == nil {
		t.Fatal("could not start preference changes")
	}
	n.syncSettingsView()
	view.Frame()
	for _, label := range []string{n.text("mode_dark"), layoutLabel("ring")} {
		if choice := radio(label); !choice.Disabled || !choice.Checked {
			t.Fatalf("pending choice %q did not update or become unavailable: %+v", label, choice)
		}
	}
	if !view.Focused("English") ||
		!view.HasText(n.text("quick_paste_full_sectors")) || !view.HasText(n.text("quick_paste_half_sectors")) {
		t.Fatal("pending choices lost focus or did not expose both ring settings")
	}
	view.ClickAt(radio(layoutLabel("list")).Bounds.Center())
	if !radio(layoutLabel("ring")).Checked || n.preferences[nativeQuickPasteLayout.Key] != "list" {
		t.Fatal("a disabled layout choice changed the pending or acknowledged value")
	}
	if !n.preferenceController.FinishWrite(color, scope) || !n.preferenceController.FinishWrite(ring, scope) {
		t.Fatal("could not finish preference changes")
	}
	n.applySavedSetting(nativeQuickPasteLayout.Key, "ring")
	n.syncSettingsView()
	view.Frame()
	if dark, light := radio(n.text("mode_dark")), radio(n.text("mode_light")); dark.Checked || !light.Checked || light.Disabled {
		t.Fatal("the rejected mode choice did not restore the acknowledged selection")
	}
	if accepted := radio(layoutLabel("ring")); !accepted.Checked || accepted.Disabled ||
		n.preferences[nativeQuickPasteLayout.Key] != "ring" || mounts != 1 || n.appearanceRevision != 0 {
		t.Fatalf("acknowledging the layout rebuilt the settings or lost the selection: %+v", accepted)
	}
	n.applySavedSetting(nativeQuickPasteLayout.Key, "single-ring")
	n.syncSettingsView()
	view.Frame()
	if !radio(layoutLabel("single-ring")).Checked || radio(layoutLabel("ring")).Checked ||
		!view.HasText(n.text("quick_paste_full_sectors")) || !view.HasText(n.text("quick_paste_half_sectors")) ||
		!n.quickPasteUsesSectors() || mounts != 1 {
		t.Fatal("single ring selection must preserve the settings view and its sector counts")
	}
}

func TestNativePasteMethodDropdown(t *testing.T) {
	n := nativeMain{session: t.Context(), showSettings: true, settingsSection: "clipboard", pasteOptions: "shortcut,keyboard,direct,special"}
	n.configured(map[string]string{"app.theme": "liquid-glass", "app.language": "en", nativePasteMethodKey: "shift_insert"})
	setHistoryInstance(&n.history, "fixture")
	view := ui.NewTester(func() {
		n.settingsUI = &nativeSettingsView{section: ui.NewSignal(n.settingsSection), bindings: make(map[uint64]func())}
		n.applyWindowTheme(ui.Current(), n.preset().Tokens())
		n.pasteMethodSetting(ui.Current())
	}, 410, 300)
	shift, ctrl, game := n.text("paste_method_shift_insert"), n.text("paste_method_ctrl_v"), n.text("paste_text")
	if !view.HasText(shift) || view.HasText(ctrl) || view.HasText(game) {
		t.Fatal("collapsed paste method should show only the current value")
	}
	scope := preferenceScope(n.history.State())
	change := n.preferenceController.BeginWrite(scope, nativePasteMethodKey, "ctrl_v")
	n.syncSettingsView()
	view.Frame()
	if !view.HasText(ctrl) || view.HasText(shift) || !n.preferenceController.FinishWrite(change, scope) {
		t.Fatal("dropdown did not reflect pending selection")
	}
	n.syncSettingsView()
	view.Frame()
	if !view.HasText(shift) || view.HasText(ctrl) {
		t.Fatal("dropdown did not restore saved selection")
	}
	if err := view.Click(shift); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	if !view.HasText(ctrl) || view.HasText(game) {
		t.Fatal("dropdown did not expose the platform paste methods")
	}
}
