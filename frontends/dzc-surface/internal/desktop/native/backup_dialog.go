package native

import (
	"errors"
	"unicode/utf8"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/dezirclip/clients/go/client"
	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/uikit"
)

// BackupDialog holds the file selection, passphrase and visible preview on the UI thread.
type BackupDialog struct {
	open, restoring, replaceConfirmed  bool
	format, mode, path                 string
	passphrase, confirmation           string
	passphraseError, confirmationError string
	message                            string
	preview                            []protocol.BackupPreviewRow
	previewAllowed, inspectionPending  bool
}

type BackupSubmission struct {
	Path, Mode, Format string
	Passphrase         *string
}

func NewBackupDialog(restoring bool) *BackupDialog {
	if restoring {
		return &BackupDialog{open: true, restoring: true, mode: "merge"}
	}
	return &BackupDialog{open: true, format: "json"}
}

func (b *BackupDialog) ClearPreview() bool {
	hadPreview := len(b.preview) != 0
	b.preview, b.previewAllowed = nil, false
	return hadPreview
}

func (b *BackupDialog) Close() {
	b.ClearPreview()
	b.open, b.passphrase, b.confirmation, b.inspectionPending = false, "", "", false
}

func (b *BackupDialog) Encrypted() bool { return b.format == "encrypted" }
func (b *BackupDialog) Restoring() bool { return b.restoring }

func (b *BackupDialog) CanSubmit() bool {
	return b.open && b.path != "" && b.format != "" && (!b.restoring || b.mode != "replace" || b.replaceConfirmed)
}

func (b *BackupDialog) BeginSelection() (restoring, encrypted bool) {
	b.message = ""
	return b.restoring, b.Encrypted()
}

// SelectFile reports whether the selected file needs to be inspected.
func (b *BackupDialog) SelectFile(path string, err error, text func(string, ...string) string) bool {
	if err != nil {
		b.message = text("native_backup_picker_failed")
		return false
	}
	if path == "" {
		return false
	}
	b.ClearPreview()
	b.path, b.replaceConfirmed, b.inspectionPending = path, false, b.restoring
	if b.restoring {
		b.format, b.passphrase, b.passphraseError = "", "", ""
	}
	return b.restoring
}

func (b *BackupDialog) BeginInspection() string {
	if !b.inspectionPending {
		return ""
	}
	b.inspectionPending = false
	b.previewAllowed = true
	return b.path
}

func (b *BackupDialog) ApplyInspection(inspection protocol.BackupInspection, err error, text func(string, ...string) string) {
	if err != nil {
		b.message = text("native_backup_preview_failed")
		return
	}
	b.format = "json"
	if inspection.Encrypted {
		b.format = "encrypted"
	}
	if b.previewAllowed {
		b.preview = inspection.Entries
	}
}

func (b *BackupDialog) Submission(text func(string, ...string) string) (BackupSubmission, bool) {
	if !b.CanSubmit() {
		return BackupSubmission{}, false
	}
	b.passphraseError, b.confirmationError, b.message = "", "", ""
	request := BackupSubmission{Path: b.path, Mode: b.mode, Format: b.format}
	if b.Encrypted() {
		if b.restoring && b.passphrase == "" {
			b.passphraseError = text("native_backup_password_required")
		}
		if !b.restoring && utf8.RuneCountInString(b.passphrase) < 12 {
			b.passphraseError = text("data.export.passphrase_too_short")
		}
		if !b.restoring && b.passphrase != b.confirmation {
			b.confirmationError = text("data.export.passphrase_mismatch")
		}
		if b.passphraseError != "" || b.confirmationError != "" {
			return BackupSubmission{}, false
		}
		value := b.passphrase
		request.Passphrase = &value
	}
	return request, true
}

func (b *BackupDialog) ApplyFailure(err error, text func(string, ...string) string) {
	var remote *client.RemoteError
	if errors.As(err, &remote) {
		switch remote.Code {
		case protocol.WireErrorCodePrivacySessionActive:
			b.message = text("native_backup_private")
			return
		case protocol.WireErrorCodeSensitiveAccessDenied:
			if !b.restoring {
				b.message = text("native_backup_protected_export")
				return
			}
		}
	}
	if b.restoring {
		b.message = text("native_backup_import_failed")
	} else {
		b.message = text("native_backup_export_failed")
	}
}

func (b *BackupDialog) View(c *ui.Context, kit uikit.Kit, text func(string, ...string) string, busy bool, browse func(string), submit func()) bool {
	title := text("data.export.title")
	if b.restoring {
		title = text("data.import.title")
	}
	kit.BackupDialog(c, &b.open, title, busy, func() {
		if b.restoring {
			b.importFields(c, kit, text, busy)
		} else {
			b.exportFields(c, kit, text, busy)
		}
		kit.BackupField(c, uikit.BackupFieldOptions{
			Label: text("data_path"), Value: &b.path, BrowseLabel: text("browse_file"),
			ReadOnly: true, Disabled: busy, OnBrowse: func() { browse(title) },
		})
		if b.restoring && b.Encrypted() {
			backupPassword(c, kit, &b.passphrase, text("data.import.passphrase_prompt"), b.passphraseError, busy)
		}
		if len(b.preview) != 0 {
			entries := make([]string, len(b.preview))
			for i, row := range b.preview {
				entries[i] = row.Content
			}
			kit.BackupPreview(c, text("data.import.preview"), entries)
		}
		if b.message != "" {
			kit.BackupError(c, b.message)
		}
	}, func() {
		label := title
		if busy {
			label = text("processing")
		}
		kit.BackupActions(c, text("cancel"), label, busy, !b.CanSubmit(), func() { b.open = false }, submit)
	})
	return b.open
}

func (b *BackupDialog) importFields(c *ui.Context, kit uikit.Kit, text func(string, ...string) string, busy bool) {
	if kit.BackupChoices(c, text("data.import.mode"), &b.mode, []uikit.SelectOption{
		{Value: "merge", Label: text("data.import.merge")},
		{Value: "replace", Label: text("data.import.replace")},
	}, busy) {
		b.replaceConfirmed = false
		if b.format != "" {
			b.message = ""
		}
	}
	if b.mode == "replace" {
		kit.BackupReplaceConfirmation(c, &b.replaceConfirmed, text("native_backup_replace_confirm"), busy || b.format == "")
	}
}

func (b *BackupDialog) exportFields(c *ui.Context, kit uikit.Kit, text func(string, ...string) string, busy bool) {
	if kit.BackupChoices(c, text("data.export.choose_format"), &b.format, []uikit.SelectOption{
		{Value: "json", Label: text("data.export.json")},
		{Value: "encrypted", Label: text("data.export.encrypted")},
	}, busy) {
		b.path, b.message, b.passphrase, b.confirmation = "", "", "", ""
		b.passphraseError, b.confirmationError = "", ""
	}
	if b.Encrypted() {
		backupPassword(c, kit, &b.passphrase, text("data.export.passphrase_prompt"), b.passphraseError, busy)
		backupPassword(c, kit, &b.confirmation, text("data.export.confirm_passphrase"), b.confirmationError, busy)
	}
}

func backupPassword(c *ui.Context, kit uikit.Kit, value *string, label, message string, busy bool) {
	kit.BackupField(c, uikit.BackupFieldOptions{Label: label, Value: value, Placeholder: "••••••••••••",
		Error: message, Password: true, Disabled: busy})
}

func PickBackupFile(window *mygo.Window, title string, text func(string, ...string) string, restoring, encrypted bool) (string, error) {
	if restoring {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: window, Title: title, Filters: []mygo.FileFilter{
			{Name: text("native_backup_files"), Extensions: []string{"json", "dzc", "tiez"}},
		}})
		if err != nil || len(paths) == 0 {
			return "", err
		}
		return paths[0], nil
	}
	filter := mygo.FileFilter{Name: text("data.export.json"), Extensions: []string{"json"}}
	if encrypted {
		filter = mygo.FileFilter{Name: text("data.export.encrypted"), Extensions: []string{"dzc"}}
	}
	return mygo.Dialog.Save(mygo.SaveDialogOptions{Parent: window, Title: title,
		DefaultPath: "clipboard-export." + filter.Extensions[0], Filters: []mygo.FileFilter{filter}})
}
