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
	for name, mode := range modes {
		data := mode.(map[string]any)
		field := data["recipes"].(map[string]any)["field"].(map[string]any)["default"].(map[string]any)
		field["fill"] = "warning"
		warning := style.Hex(data["tokens"].(map[string]any)["warning"].(string))
		wantFill[name] = color.RGBA{R: warning.R, G: warning.G, B: warning.B, A: warning.A}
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
				stageBackupRestore(t, restore, "fixture.dzc")
				inspection, ok := restore.BeginInspection(backupTestAuthority)
				if !ok {
					t.Fatal("backup fixture did not start inspection")
				}
				digest := strings.Repeat("a", 64)
				restore.FinishInspection(inspection, backupTestAuthority, protocol.BackupInspection{Encrypted: true, SourceSha256: &digest}, nil)

				view := ui.NewTester(window.view, 460, 440)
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
				replace := window.text("data.import.replace")
				if err := view.Click(replace); err != nil || restore.CanSubmit() {
					t.Fatalf("selecting replacement must wait for confirmation: %v", err)
				}
				confirm := window.text("native_backup_replace_confirm")
				if err := view.Click(confirm); err != nil || !restore.CanSubmit() {
					t.Fatalf("checking replacement did not update the authorized form: %v", err)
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
			})
		}
	}
}
