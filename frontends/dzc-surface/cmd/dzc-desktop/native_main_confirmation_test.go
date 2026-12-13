package main

import (
	"encoding/json"
	"image/color"
	"strings"
	"testing"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/controls"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/patterns"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-presets"
)

func TestNativePortableConfirmationRetainsActionsInAShortWindow(t *testing.T) {
	raw, err := presets.ReadRecipe("macos")
	if err != nil {
		t.Fatal(err)
	}
	var document map[string]any
	if err := json.Unmarshal(raw, &document); err != nil {
		t.Fatal(err)
	}
	mode := document["modes"].(map[string]any)["light"].(map[string]any)
	recipes := mode["recipes"].(map[string]any)
	recipes["primaryButton"].(map[string]any)["default"].(map[string]any)["fill"] = "warning"
	warning := style.Hex(mode["tokens"].(map[string]any)["warning"].(string))
	content, err := json.Marshal(document)
	if err != nil {
		t.Fatal(err)
	}
	recipe := json.RawMessage(content)
	catalog, err := json.Marshal([]protocol.DesktopThemePackage{{
		Format: "dezirclip-theme", Version: 2, Id: "confirmation", Name: "Confirmation", Base: "macos", Recipe: &recipe,
	}})
	if err != nil {
		t.Fatal(err)
	}
	n := nativeMain{session: t.Context(), mode: "light", preferences: map[string]string{"app.language": "en"}}
	n.configureThemes("custom:confirmation", "", string(catalog))
	n.theme = "custom:confirmation"

	open, busy := ui.NewSignal(false), ui.NewSignal(false)
	accepted := 0
	const width, height = 300, 206
	view := ui.NewTester(func() {
		c := ui.Current()
		ui.Button("Open confirmation").OnClick(func() { open.Set(true) })
		n.nativeConfirmation(c, n.mainDialogs(), open, patterns.EditorDialog, controls.ConfirmationOptions{
			DialogOptions: controls.DialogOptions{Title: "Delete selected entries", Busy: busy.Get},
			CloseLabel:    "Close confirmation", CancelLabel: "Cancel", ConfirmLabel: "Delete",
			Message:   strings.Repeat("Review the selected entries before continuing. 请先检查所选项目。\n", 14),
			OnConfirm: func() { accepted++; busy.Set(true) },
		})
	}, width, height)

	if err := view.Click("Open confirmation"); err != nil {
		t.Fatal(err)
	}
	cancel, ok := view.AccessByRole(ui.RoleButton, "Cancel")
	if !ok || !cancel.Focused {
		t.Fatalf("Cancel did not receive initial focus: %+v", cancel)
	}
	for _, label := range []string{"Cancel", "Delete", "Close confirmation"} {
		action, ok := view.AccessByRole(ui.RoleButton, label)
		rect := action.Bounds
		if !ok || action.Offscreen || rect.X < 0 || rect.Y < 0 ||
			rect.X+rect.W > width || rect.Y+rect.H > height {
			t.Fatalf("a long message made %q unreachable: %+v", label, action)
		}
	}
	confirm, _ := view.AccessByRole(ui.RoleButton, "Delete")
	got := view.Image().RGBAAt(int(confirm.Bounds.X+6), int(confirm.Bounds.Center().Y))
	if want := (color.RGBA{R: warning.R, G: warning.G, B: warning.B, A: warning.A}); got != want {
		t.Fatalf("confirmation fill = %v, want the portable recipe's %v", got, want)
	}

	if err := view.Click("Delete"); err != nil || accepted != 1 || !open.Peek() {
		t.Fatalf("confirmation did not preserve the in-flight action: clicks=%d open=%t err=%v", accepted, open.Peek(), err)
	}
	view.Key(0, ui.KeyEscape)
	view.ClickAt(ui.Point{X: 2, Y: 2})
	for _, label := range []string{"Cancel", "Delete", "Close confirmation"} {
		action, ok := view.AccessByRole(ui.RoleButton, label)
		if !ok || !action.Disabled {
			t.Fatalf("busy confirmation left %q enabled: %+v", label, action)
		}
		_ = view.Click(label)
	}
	if !open.Peek() || accepted != 1 {
		t.Fatal("a busy confirmation was dismissed or dispatched twice")
	}
	busy.Set(false)
	view.Frame()
	view.Key(0, ui.KeyEscape)
	opener, ok := view.AccessByRole(ui.RoleButton, "Open confirmation")
	if open.Peek() || !ok || !opener.Focused {
		t.Fatalf("dismissal did not restore the opener: open=%t opener=%+v", open.Peek(), opener)
	}

	setHistoryInstance(&n.history, "confirmation-fixture")
	n.openClearHistory()
	view = ui.NewTester(n.windowContent(), width, height)
	if _, ok := view.AccessByRole(ui.RoleDialog, n.text("clear_confirm_title")); !ok {
		t.Fatal("the application's clear-history request did not open a dialog")
	}
	view.Key(0, ui.KeyEscape)
	if _, ok := view.AccessByRole(ui.RoleDialog, n.text("clear_confirm_title")); ok || n.mutating {
		t.Fatal("dismissing the clear-history request initiated a clipboard change or retained its dialog")
	}
}
