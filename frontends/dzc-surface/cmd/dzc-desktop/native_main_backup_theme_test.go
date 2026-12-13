package main

import (
	"encoding/json"
	"image/color"
	"strings"
	"testing"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/internal/desktop/native"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-presets"
)

func TestNativePortableBackupUsesTheScopedFieldAndRetainsReplacementConsent(t *testing.T) {
	raw, err := presets.ReadRecipe("macos")
	if err != nil {
		t.Fatal(err)
	}
	var document map[string]any
	if err := json.Unmarshal(raw, &document); err != nil {
		t.Fatal(err)
	}
	modes := document["modes"].(map[string]any)
	wantFill := make(map[string]color.RGBA)
	wantInactiveChoice := make(map[string]color.RGBA)
	wantCheckmark := make(map[string]color.RGBA)
	for name, mode := range modes {
		data := mode.(map[string]any)
		recipes, tokens := data["recipes"].(map[string]any), data["tokens"].(map[string]any)
		for component, fill := range map[string]string{"field": "warning", "primaryButton": "warning", "button": "success"} {
			recipes[component].(map[string]any)["default"].(map[string]any)["fill"] = fill
		}
		warning, success := style.Hex(tokens["warning"].(string)), style.Hex(tokens["success"].(string))
		accent := style.Hex(tokens["accent"].(string))
		wantFill[name] = color.RGBA{R: warning.R, G: warning.G, B: warning.B, A: warning.A}
		wantInactiveChoice[name] = color.RGBA{R: success.R, G: success.G, B: success.B, A: success.A}
		wantCheckmark[name] = color.RGBA{R: accent.R, G: accent.G, B: accent.B, A: accent.A}
	}
	data, err := json.Marshal(document)
	if err != nil {
		t.Fatal(err)
	}
	recipe := json.RawMessage(data)
	portable, err := json.Marshal([]protocol.DesktopThemePackage{{
		Format: "dezirclip-theme", Version: 2, Id: "backup-test", Name: "Backup test", Base: "mica", Recipe: &recipe,
	}})
	if err != nil {
		t.Fatal(err)
	}
	legacy := `[{"format":"dezirclip-theme","version":1,"id":"backup-test","name":"Backup test","base":"mica","css":":root { --dc-surface-window:#dddddd; }"}]`
	for _, mode := range []string{"light", "dark"} {
		for _, version := range []string{"recipe", "css"} {
			t.Run(mode+"/"+version, func(t *testing.T) {
				window := nativeMain{showSettings: true, settingsSection: "data", mode: mode,
					preferences: map[string]string{"app.language": "en"}}
				const selection = "custom:backup-test"
				if version == "recipe" {
					window.configureThemes(selection, "", string(portable))
				} else {
					window.configureThemes(selection, legacy, "")
				}
				window.theme = selection
				window.backup = native.NewBackupRestoreDialog()
				restore := window.backup
				merge, replace := window.text("data.import.merge"), window.text("data.import.replace")
				confirm := window.text("native_backup_replace_confirm")
				view := ui.NewTester(window.windowContent(), 460, 440)
				if version == "recipe" {
					if err := view.Click(replace); err != nil {
						t.Fatal(err)
					}
					consent, ok := view.AccessByRole(ui.RoleCheckBox, confirm)
					if !ok || !consent.Disabled || consent.Checked || consent.Offscreen {
						t.Fatalf("unverified replacement exposed actionable consent: %+v", consent)
					}
					view.ClickAt(consent.Bounds.Center())
					if checked, _ := view.AccessByRole(ui.RoleCheckBox, confirm); checked.Checked || restore.CanSubmit() {
						t.Fatal("the disabled checkbox accepted consent without a verified source")
					}
					if err := view.Click(merge); err != nil {
						t.Fatal(err)
					}
					view.MoveTo(ui.Point{X: 1, Y: 1})
				}
				stageBackupRestore(t, restore, "fixture.dzc")
				inspection, ok := restore.BeginInspection(backupTestAuthority)
				if !ok {
					t.Fatal("backup fixture did not start inspection")
				}
				digest := strings.Repeat("a", 64)
				restore.FinishInspection(inspection, backupTestAuthority, protocol.BackupInspection{Encrypted: true, SourceSha256: &digest}, nil)
				view.Frame()
				if version == "recipe" {
					for _, expected := range []struct {
						label   string
						checked bool
						fill    color.RGBA
					}{{merge, true, wantFill[mode]}, {replace, false, wantInactiveChoice[mode]}} {
						choice, ok := view.AccessByRole(ui.RoleRadio, expected.label)
						if !ok || choice.Checked != expected.checked || choice.Disabled || choice.Offscreen {
							t.Fatalf("incorrect restore mode radio: %+v", choice)
						}
						x, y := int(choice.Bounds.X+7), int(choice.Bounds.Center().Y)
						if fill := view.Image().RGBAAt(x, y); fill != expected.fill {
							t.Fatalf("%s fill is %v, want %v", expected.label, fill, expected.fill)
						}
					}
				}
				path, ok := view.AccessByRole(ui.RoleTextField, window.text("data.backup.file"))
				if !ok || !path.ReadOnly || path.Value != "fixture.dzc" {
					t.Fatalf("backup path must remain readable and read-only: %+v", path)
				}
				x := int(path.Bounds.X + path.Bounds.W - 7)
				y := int(path.Bounds.Y + path.Bounds.H/2)
				fill := view.Image().RGBAAt(x, y)
				if (fill == wantFill[mode]) != (version == "recipe") {
					t.Fatalf("%s field fill is %v, portable recipe fill is %v", version, fill, wantFill[mode])
				}
				view.ClickAt(path.Bounds.Center())
				if field, ok := view.AccessByRole(ui.RoleTextField, path.Name); !ok || !field.Focused {
					t.Fatalf("read-only path cannot be focused for selection: %+v", field)
				}
				view.Type("unselected")
				if field, ok := view.AccessByRole(ui.RoleTextField, path.Name); !ok || field.Value != path.Value {
					t.Fatalf("typing changed the selected backup path: %+v", field)
				}

				passphrase, ok := view.AccessByRole(ui.RoleTextField, window.text("data.import.passphrase_prompt"))
				if !ok || !passphrase.Password || passphrase.ReadOnly {
					t.Fatalf("encrypted backups require an editable password field: %+v", passphrase)
				}
				x = int(passphrase.Bounds.X + passphrase.Bounds.W - 7)
				y = int(passphrase.Bounds.Center().Y)
				if fill := view.Image().RGBAAt(x, y); (fill == wantFill[mode]) != (version == "recipe") {
					t.Fatalf("%s passphrase fill is %v, portable recipe fill is %v", version, fill, wantFill[mode])
				}
				if version == "recipe" {
					initial, _ := view.AccessByRole(ui.RoleRadio, merge)
					view.ClickAt(initial.Bounds.Center())
					view.Key(0, ui.KeyRight)
				} else if err := view.Click(replace); err != nil {
					t.Fatal(err)
				}
				if selected, ok := view.AccessByRole(ui.RoleRadio, replace); !ok || !selected.Checked || restore.CanSubmit() {
					t.Fatalf("selecting replacement must wait for confirmation: %+v", selected)
				}
				if version == "recipe" {
					view.Key(0, ui.KeyTab)
					consent, ok := view.AccessByRole(ui.RoleCheckBox, confirm)
					if !ok || !consent.Focused || consent.Disabled || consent.Checked {
						t.Fatalf("verified replacement did not focus its checkbox: %+v", consent)
					}
					view.Key(0, ui.KeySpace)
					x, y := int(consent.Bounds.X+6), int(consent.Bounds.Center().Y)
					if fill := view.Image().RGBAAt(x, y); fill != wantCheckmark[mode] {
						t.Fatalf("selected consent fill is %v, recipe accent is %v", fill, wantCheckmark[mode])
					}
				} else if err := view.Click(confirm); err != nil {
					t.Fatal(err)
				}
				if consent, ok := view.AccessByRole(ui.RoleCheckBox, confirm); !ok || !consent.Checked || !restore.CanSubmit() {
					t.Fatalf("checking replacement did not update the authorized form: %+v", consent)
				}
				view.Resize(250, 300)
				cancel := window.text("cancel")
				if button, ok := view.AccessByRole(ui.RoleButton, cancel); !ok || button.Offscreen || button.Bounds.H <= 0 {
					t.Fatalf("cancel was clipped when the dialog shrank: %+v", button)
				}
				view.Key(0, ui.KeyEscape)
				if window.backup != nil {
					t.Fatal("Escape did not retire the backup form")
				}
				if version == "recipe" {
					checkPortableExportRadios(t, &window, view)
				}
			})
		}
	}
}

func checkPortableExportRadios(t *testing.T, window *nativeMain, view *ui.Tester) {
	t.Helper()
	form := native.NewBackupExportDialog(backupTestAuthority)
	window.backup = form
	window.syncNativeView()
	view.Resize(460, 440)
	selection, ok := form.BeginSelection(backupTestAuthority)
	if !ok {
		t.Fatal("backup fixture did not start a destination picker")
	}
	view.Frame()
	jsonLabel, encryptedLabel := window.text("data.export.json"), window.text("data.export.encrypted")
	for _, label := range []string{jsonLabel, encryptedLabel} {
		if choice, ok := view.AccessByRole(ui.RoleRadio, label); !ok || !choice.Disabled || choice.Offscreen || choice.Bounds.H <= 0 {
			t.Fatalf("picker did not disable %q: %+v", label, choice)
		}
	}
	encrypted, _ := view.AccessByRole(ui.RoleRadio, encryptedLabel)
	view.ClickAt(encrypted.Bounds.Center())
	if form.Encrypted() {
		t.Fatal("the disabled export option changed while the picker was open")
	}
	form.FinishSelection(selection, "fixture.json", backupTestAuthority, nil)
	view.Frame()
	plain, ok := view.AccessByRole(ui.RoleRadio, jsonLabel)
	if !ok || plain.Disabled || !plain.Checked || !form.CanSubmit() {
		t.Fatalf("picker did not restore the selected JSON option: %+v", plain)
	}
	view.ClickAt(plain.Bounds.Center())
	view.Key(0, ui.KeyRight)
	if !form.Encrypted() || form.CanSubmit() {
		t.Fatal("keyboard selection did not switch the export format and clear the destination")
	}
}
