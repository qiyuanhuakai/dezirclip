package main

import (
	"encoding/json"
	"image/color"
	"testing"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-presets/recipes"
)

func TestNativeStorageLimitMatchesServiceBounds(t *testing.T) {
	for input, expected := range map[string]string{
		"5": "50", "0052": "52", "99999": "99999", "100000": "99999",
		"9999999999999999999999999": "99999", "": "", "3.5": "", "-1": "",
	} {
		got, valid := nativeBoundedNumber(input, 50, 99999)
		if got != expected || valid != (expected != "") {
			t.Errorf("storage limit %q = %q, %t, want %q", input, got, valid, expected)
		}
	}
}

func TestNativeIdleDurationMatchesRendererBounds(t *testing.T) {
	for input, expected := range map[string]string{
		"000": "5", "5": "5", " 0060 ": "60", "3601": "3600", "92233720368547758080": "3600", "5.0": "",
	} {
		got, valid := nativeBoundedNumber(input, minIdleSeconds, maxIdleSeconds)
		if got != expected || valid != (expected != "") {
			t.Errorf("idle duration %q = %q, %t, want %q", input, got, valid, expected)
		}
	}
}

func TestNativePortableNumericSettingUsesFieldPaintAndRestoresInvalidDraft(t *testing.T) {
	raw, err := recipes.Read("macos")
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	light := doc["modes"].(map[string]any)["light"].(map[string]any)
	field := light["recipes"].(map[string]any)["field"].(map[string]any)
	field["default"].(map[string]any)["fill"] = "warning"
	fill := style.Hex(light["tokens"].(map[string]any)["warning"].(string))
	encoded, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	recipe := json.RawMessage(encoded)
	catalog, err := json.Marshal([]protocol.DesktopThemePackage{{
		Format: "dezirclip-theme", Version: 2, Id: "field-test",
		Name: "Field test", Base: "macos", Recipe: &recipe,
	}})
	if err != nil {
		t.Fatal(err)
	}

	const selection, label = "custom:field-test", "Idle timeout"
	window := nativeMain{theme: selection, mode: "light", preferences: map[string]string{"app.language": "en"}}
	window.configureThemes(selection, "", string(catalog))
	view := ui.NewTester(func() {
		ui.Column().Style(style.Width(style.Fill), style.Padding(12)).Children(func() {
			window.numberSetting(ui.Current(), "app.idle_destroy_seconds", label, "", 30, minIdleSeconds, maxIdleSeconds)
		})
	}, 420, 150)
	input, ok := view.AccessByRole(ui.RoleTextField, label)
	if !ok || input.Offscreen || input.Value != "30" {
		t.Fatalf("numeric setting did not expose its current value: %+v", input)
	}
	want := color.RGBA{R: fill.R, G: fill.G, B: fill.B, A: fill.A}
	if pixel := view.Image().RGBAAt(int(input.Bounds.X)+12, int(input.Bounds.Center().Y)); pixel != want {
		t.Fatalf("setting did not use scoped field paint: got %v, want %v", pixel, want)
	}

	view.ClickAt(input.Bounds.Center())
	view.Type("invalid")
	if draft, _ := view.AccessByRole(ui.RoleTextField, label); draft.Value != "invalid" {
		t.Fatalf("focus did not select the numeric draft: %+v", draft)
	}
	view.Key(0, ui.KeyEnter)
	if restored, _ := view.AccessByRole(ui.RoleTextField, label); restored.Value != "30" || !restored.Focused {
		t.Fatalf("validation did not restore the saved value in place: %+v", restored)
	}
}
