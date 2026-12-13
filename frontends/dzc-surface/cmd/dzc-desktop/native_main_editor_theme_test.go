package main

import (
	"context"
	"encoding/json"
	"image/color"
	"testing"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/entryedit"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/internal/desktop/native"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-presets"
)

func TestNativePortableEditorRetainsIMEAndGuardsShortDialogActions(t *testing.T) {
	raw, err := presets.ReadRecipe("macos")
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	light := doc["modes"].(map[string]any)["light"].(map[string]any)
	recipes := light["recipes"].(map[string]any)
	recipes["field"].(map[string]any)["default"].(map[string]any)["fill"] = "warning"
	warning := style.Hex(light["tokens"].(map[string]any)["warning"].(string))
	encoded, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	portable := json.RawMessage(encoded)
	catalog, err := json.Marshal([]protocol.DesktopThemePackage{{
		Format: "dezirclip-theme", Version: 2, Id: "editor-test", Name: "Entry editor test", Base: "macos", Recipe: &portable,
	}})
	if err != nil {
		t.Fatal(err)
	}
	window := nativeMain{session: t.Context(), private: true, mode: "light", preferences: map[string]string{"app.language": "en"}}
	window.configureThemes("custom:editor-test", "", string(catalog))
	window.theme = "custom:editor-test"
	setHistoryInstance(&window.history, "fixture")

	const draftText = "第一行\n第二行"
	fits := false
	releaseSave := make(chan struct{})
	controller := entryedit.NewAddition(t.Context(), window.history.State(), "", entryedit.Ports{
		Fits: func(string, bool) bool { return fits },
		Add: func(ctx context.Context, scope protocol.LibraryStateParams, kind, text, tag string, confirmed bool) error {
			if scope.ServiceInstanceId != "fixture" || text != draftText || kind != "code" || tag != "" || !confirmed {
				t.Errorf("save escaped the authorized draft: scope=%+v kind=%q text=%q tag=%q confirmed=%t", scope, kind, text, tag, confirmed)
			}
			select {
			case <-releaseSave:
				return entryedit.ErrConflict
			case <-ctx.Done():
				return ctx.Err()
			}
		},
	})
	form := native.NewEntryEditor(controller)
	window.editor = form
	t.Cleanup(window.closeEntryEditor)

	const width, shortHeight = 300, 206
	view := ui.NewTester(window.windowContent(), width, 490)
	fieldLabel, saveLabel := window.text("native_entry_text"), window.text("common_save")
	closeLabel, cancelLabel := window.text("common_close"), window.text("common_cancel")
	field, ok := view.AccessByRole(ui.RoleTextField, fieldLabel)
	if !ok || !field.Multiline || !field.Focused || field.Bounds.H != 126 {
		t.Fatalf("editor did not focus its fixed multiline field: %+v", field)
	}
	if active, noInputMethod := view.TextInputActive(); !active || noInputMethod {
		t.Fatal("the focused editor did not enable the input method")
	}
	view.Compose("第一", 2)
	if _, composing := view.TextCaret(); !composing || controller.State().Draft.Text != "" {
		t.Fatal("preedit must stay in the input method until committed")
	}
	view.Type("第一行")
	view.Key(0, ui.KeyEnter)
	view.Compose("第二", 2)
	view.Type("第二行")
	if got := controller.State().Draft.Text; got != draftText {
		t.Fatalf("multiline IME commit = %q, want %q", got, draftText)
	}
	if button, ok := view.AccessByRole(ui.RoleButton, saveLabel); !ok || !button.Disabled {
		t.Fatal("private draft became savable before confirming it")
	}

	code, ok := view.AccessByRole(ui.RoleRadio, window.text("type_code"))
	if !ok || code.Offscreen {
		t.Fatalf("code choice is unreachable: %+v", code)
	}
	view.ClickAt(code.Bounds.Center())
	if controller.State().Draft.Kind != "code" {
		t.Fatal("selecting the themed kind choice did not update the draft")
	}
	field, _ = view.AccessByRole(ui.RoleTextField, fieldLabel)
	got := view.Image().RGBAAt(int(field.Bounds.X+16), int(field.Bounds.Y+field.Bounds.H-14))
	if want := (color.RGBA{R: warning.R, G: warning.G, B: warning.B, A: warning.A}); got != want {
		t.Fatalf("multiline field fill = %v, want its scoped recipe fill %v", got, want)
	}

	view.Resize(width, shortHeight)
	field, _ = view.AccessByRole(ui.RoleTextField, fieldLabel)
	confirmLabel := window.text("privacy_manual_confirm")
	confirm, ok := view.AccessByRole(ui.RoleCheckBox, confirmLabel)
	if !ok || !confirm.Offscreen {
		t.Fatalf("short window did not hide the lower privacy control behind the scroller: %+v", confirm)
	}
	for _, label := range []string{closeLabel, cancelLabel, saveLabel} {
		button, ok := view.AccessByRole(ui.RoleButton, label)
		bounds := button.Bounds
		if !ok || button.Offscreen || bounds.X < 0 || bounds.Y < 0 ||
			bounds.X+bounds.W > width || bounds.Y+bounds.H > shortHeight {
			t.Fatalf("%s is not reachable outside the scrolling body: %+v", label, button)
		}
	}
	saveBefore, _ := view.AccessByRole(ui.RoleButton, saveLabel)
	view.Scroll(field.Bounds.Center(), 0, 200)
	confirm, _ = view.AccessByRole(ui.RoleCheckBox, confirmLabel)
	if confirm.Offscreen {
		t.Fatalf("scrolling did not reveal the privacy confirmation: %+v (field: %+v)", confirm, field)
	}
	view.ClickAt(confirm.Bounds.Center())
	saveAfter, _ := view.AccessByRole(ui.RoleButton, saveLabel)
	if saveAfter.Disabled || !controller.State().Draft.Confirmed || saveAfter.Bounds != saveBefore.Bounds {
		t.Fatalf("scrolling did not keep the save action fixed and available: before=%+v after=%+v", saveBefore, saveAfter)
	}
	view.ClickAt(saveAfter.Bounds.Center())
	if controller.State().Feedback != entryedit.TooLarge || controller.State().Saving {
		t.Fatal("the actual save action bypassed size validation")
	}

	fits = true
	posted := make(chan func() bool, 1)
	if !controller.Save(window.private, func(apply func() bool) { posted <- apply }) {
		t.Fatal("the validated fixture could not start saving")
	}
	form.Publish()
	view.Frame()
	view.Key(0, ui.KeyEscape)
	for _, label := range []string{closeLabel, cancelLabel, saveLabel} {
		button, _ := view.AccessByRole(ui.RoleButton, label)
		if !button.Disabled || button.Offscreen {
			t.Fatalf("busy dialog did not protect the %s action: %+v", label, button)
		}
	}
	field, _ = view.AccessByRole(ui.RoleTextField, fieldLabel)
	if window.editor != form || !form.Open() || !field.ReadOnly {
		t.Fatalf("busy save lost the current form or kept editing enabled: same=%t open=%t field=%+v", window.editor == form, form.Open(), field)
	}
	close(releaseSave)
	select {
	case apply := <-posted:
		if apply() {
			t.Fatal("a conflicting result completed a save")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("the save fixture did not post its result")
	}
	form.Publish()
	view.Frame()
	closeButton, _ := view.AccessByRole(ui.RoleButton, closeLabel)
	saveButton, _ := view.AccessByRole(ui.RoleButton, saveLabel)
	if !saveButton.Disabled || closeButton.Offscreen || closeButton.Disabled || controller.State().Feedback != entryedit.Conflict {
		t.Fatalf("conflict did not preserve the draft and reachable close: save=%+v close=%+v", saveButton, closeButton)
	}
	view.ClickAt(closeButton.Bounds.Center())
	if window.editor != nil || form.Open() || controller.State() != (entryedit.Snapshot{}) {
		t.Fatal("the close action did not clear the draft")
	}
}
