package main

import (
	"encoding/json"
	"image/color"
	"slices"
	"testing"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/controls"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-presets/recipes"
)

func TestNativePortableUpdateChannelKeepsHelpOpenWhileSaving(t *testing.T) {
	raw, err := recipes.Read("macos")
	if err != nil {
		t.Fatal(err)
	}
	var document map[string]any
	if err := json.Unmarshal(raw, &document); err != nil {
		t.Fatal(err)
	}
	light := document["modes"].(map[string]any)["light"].(map[string]any)
	primary := light["recipes"].(map[string]any)["primaryButton"].(map[string]any)
	primary["default"].(map[string]any)["fill"] = "warning"
	warning := style.Hex(light["tokens"].(map[string]any)["warning"].(string))
	encoded, err := json.Marshal(document)
	if err != nil {
		t.Fatal(err)
	}
	portable := json.RawMessage(encoded)
	catalog, err := json.Marshal([]protocol.DesktopThemePackage{{
		Format: "dezirclip-theme", Version: 2, Id: "channel-test",
		Name: "Channel test", Base: "macos", Recipe: &portable,
	}})
	if err != nil {
		t.Fatal(err)
	}
	const width = 254
	window := nativeMain{session: t.Context(), showSettings: true, settingsSection: "about"}
	window.configured(map[string]string{
		"app.theme": "custom:channel-test", "app.portable_themes": string(catalog),
		"app.color_mode": "light", "app.language": "en", protocol.SettingUpdateChannel: "stable",
	})
	setHistoryInstance(&window.history, "fixture")
	builds := 0
	view := ui.NewTester(func() {
		builds++
		c := ui.Current()
		window.settingsUI = &nativeSettingsView{section: ui.NewSignal("about"), bindings: make(map[uint64]func())}
		window.applyWindowTheme(c, window.preset().Tokens())
		ui.Column().Style(style.Width(style.Fill), style.Padding(8), style.Gap(4)).Children(func() {
			window.updateSettings(c)
		})
	}, width, 410)
	settings := protocol.UpdateChannelSetting()
	stable := window.text(settings.OptionLabelKeys["stable"])
	preview := window.text(settings.OptionLabelKeys["preview"])
	help := window.settingsHelpLabel(window.text(protocol.SettingUpdateChannelLabel))
	radio := func(label string) ui.AccessInfo {
		t.Helper()
		info, ok := view.AccessByRole(ui.RoleRadio, label)
		if !ok || info.Offscreen || info.Bounds.X < 0 || info.Bounds.X+info.Bounds.W > width {
			t.Fatalf("update channel choice %q is unreachable: %+v", label, info)
		}
		return info
	}
	initial := radio(stable)
	if !initial.Checked || initial.Disabled || radio(preview).Checked {
		t.Fatalf("update channel did not expose the current selection: %+v", initial)
	}
	want := color.RGBA{R: warning.R, G: warning.G, B: warning.B, A: warning.A}
	if got := view.Image().RGBAAt(int(initial.Bounds.X)+9, int(initial.Bounds.Center().Y)); got != want {
		t.Fatalf("selected channel did not use the scoped primary fill: got %v, want %v", got, want)
	}
	if err := view.Focus(help); err != nil {
		t.Fatal(err)
	}
	view.Key(0, ui.KeyEnter)
	if !view.HasText(window.text("updater_stable_hint")) || !view.Focused(help) {
		t.Fatal("stable help did not open in place")
	}
	scope := preferenceScope(window.history.State())
	pending := window.preferenceController.BeginWrite(scope, protocol.SettingUpdateChannel, "preview")
	if pending == nil {
		t.Fatal("could not start the update-channel change")
	}
	window.syncSettingsView()
	view.Frame()
	busy := radio(preview)
	if !busy.Checked || !busy.Disabled || !radio(stable).Disabled ||
		!view.HasText(window.text("updater_preview_hint")) || !view.Focused(help) {
		t.Fatalf("pending selection did not update the retained radio group and help: %+v", busy)
	}
	view.ClickAt(radio(stable).Bounds.Center())
	if !radio(preview).Checked || window.preferences[protocol.SettingUpdateChannel] != "stable" {
		t.Fatal("the busy selector overwrote the pending or acknowledged channel")
	}
	if err := view.Focus(help); err != nil {
		t.Fatal(err)
	}
	if !window.preferenceController.FinishWrite(pending, scope) {
		t.Fatal("could not acknowledge the update-channel change")
	}
	window.applySavedSetting(protocol.SettingUpdateChannel, "preview")
	window.syncSettingsView()
	view.Frame()
	if accepted := radio(preview); !accepted.Checked || accepted.Disabled ||
		!view.HasText(window.text("updater_preview_hint")) || view.HasText(window.text("updater_stable_hint")) ||
		!view.Focused(help) || builds != 1 || window.settingsSection != "about" || window.appearanceRevision != 0 {
		t.Fatalf("acknowledging the channel rebuilt the settings or lost the open help: %+v", accepted)
	}
}

func TestNativePortableUpdateChannelUsesOneKeyboardSelection(t *testing.T) {
	value, busy := ui.NewSignal("stable"), ui.NewSignal(false)
	window := nativeMain{mode: "light"}
	kit, ok := window.builtinRecipeKit()
	if !ok {
		t.Fatal("could not load the scoped theme recipe")
	}
	var requests []string
	view := ui.NewTester(func() {
		portableSettingChoices(ui.Current(), kit, value, "Channel", []controls.RadioOption{
			{Label: "Stable", Value: "stable"}, {Label: "Preview", Value: "preview"},
		}, busy.Get, func(selected string) { requests = append(requests, selected) })
	}, 240, 100)
	if err := view.Focus("Stable"); err != nil {
		t.Fatal(err)
	}
	view.Key(0, ui.KeyRight)
	view.Key(0, ui.KeySpace)
	if !view.Focused("Preview") || value.Peek() != "preview" || !slices.Equal(requests, []string{"preview"}) {
		t.Fatalf("keyboard selection did not retain one focused radio and request: %q, %v", value.Peek(), requests)
	}
	busy.Set(true)
	view.Frame()
	stable, ok := view.AccessByRole(ui.RoleRadio, "Stable")
	if !ok || !stable.Disabled {
		t.Fatalf("a busy group left a radio enabled: %+v", stable)
	}
	view.ClickAt(stable.Bounds.Center())
	if value.Peek() != "preview" || len(requests) != 1 {
		t.Fatal("a busy group dispatched another update-channel request")
	}
}
