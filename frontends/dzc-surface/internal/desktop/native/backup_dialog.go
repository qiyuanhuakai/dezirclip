package native

import (
	"errors"
	"unicode/utf8"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/dezirclip/clients/go/client"
	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/backuprestore"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/uikit"
)

// BackupDialog holds the file selection, passphrase and visible preview on the UI thread.
type BackupDialog struct {
	open, restoring                    bool
	format, path                       string
	restore                            backuprestore.Controller
	passphrase, confirmation           string
	passphraseError, confirmationError string
	message                            string
	preview                            []protocol.BackupPreviewRow
	previewAllowed                     bool
	resumePreview                      bool
}

type BackupSubmission struct {
	Path, Mode, Format   string
	Passphrase           *string
	Authority            backuprestore.Authority
	ExpectedSourceSha256 *string
}

func NewBackupDialog(restoring bool) *BackupDialog {
	if restoring {
		return &BackupDialog{open: true, restoring: true}
	}
	return &BackupDialog{open: true, format: "json"}
}

func (b *BackupDialog) ClearPreview() bool {
	hadPreview := len(b.preview) != 0
	b.resumePreview = b.resumePreview || hadPreview || b.previewAllowed
	b.preview, b.previewAllowed = nil, false
	return hadPreview
}

func (b *BackupDialog) Close() {
	b.ClearPreview()
	b.open, b.passphrase, b.confirmation = false, "", ""
	b.resumePreview = false
	b.restore = backuprestore.Controller{}
}

func (b *BackupDialog) Encrypted() bool {
	if b.restoring {
		return b.restore.Encrypted()
	}
	return b.format == "encrypted"
}
func (b *BackupDialog) Restoring() bool { return b.restoring }

func (b *BackupDialog) CanSubmit() bool {
	if b.restoring {
		return b.open && b.restore.CanSubmit()
	}
	return b.open && b.path != "" && b.format != ""
}

func (b *BackupDialog) BeginSelection() (restoring, encrypted bool) {
	b.message = ""
	return b.restoring, b.Encrypted()
}

// SelectFile reports whether the selected file needs to be inspected.
func (b *BackupDialog) SelectFile(path string, authority backuprestore.Authority, err error, text func(string, ...string) string) bool {
	if err != nil {
		b.message = text("native_backup_picker_failed")
		return false
	}
	if path == "" {
		return false
	}
	b.ClearPreview()
	b.resumePreview = false
	if b.restoring {
		b.restore.Select(backuprestore.Target{Path: path, Authority: authority})
		b.passphrase, b.passphraseError = "", ""
		return true
	}
	b.path = path
	return false
}

func (b *BackupDialog) BeginInspection(authority backuprestore.Authority) (backuprestore.Inspection, bool) {
	request, ok := b.restore.BeginInspection(authority)
	if !ok && b.resumePreview {
		request, ok = b.restore.BeginPreview(authority)
	}
	if ok {
		b.previewAllowed = true
		b.resumePreview = false
	}
	return request, ok
}

func (b *BackupDialog) ApplyInspection(request backuprestore.Inspection, authority backuprestore.Authority, inspection protocol.BackupInspection, err error, text func(string, ...string) string) {
	sourceSHA256 := ""
	if inspection.SourceSha256 != nil {
		sourceSHA256 = *inspection.SourceSha256
	}
	switch b.restore.ResolveInspection(request, authority, inspection.Encrypted, err == nil, sourceSHA256) {
	case backuprestore.InspectionRetired:
		return
	case backuprestore.InspectionSourceChanged:
		b.applyChangedSource(text)
		return
	}
	allowPreview := b.previewAllowed
	b.previewAllowed = false
	if err != nil {
		b.resumePreview = false
		b.message = text("native_backup_preview_failed")
		return
	}
	if len(inspection.Entries) == 0 {
		b.resumePreview = false
	}
	if allowPreview {
		b.preview = inspection.Entries
	}
}

func (b *BackupDialog) applyChangedSource(text func(string, ...string) string) {
	b.restore.Invalidate()
	b.ClearPreview()
	b.resumePreview = false
	b.passphrase, b.passphraseError = "", ""
	b.message = text("native_backup_source_changed")
}

func (b *BackupDialog) Submission(authority backuprestore.Authority, text func(string, ...string) string) (BackupSubmission, bool) {
	if !b.CanSubmit() {
		return BackupSubmission{}, false
	}
	b.passphraseError, b.confirmationError, b.message = "", "", ""
	request := BackupSubmission{Path: b.path, Format: b.format}
	if b.restoring {
		selection, ok := b.restore.Submission(authority)
		if !ok {
			b.message = text("native_backup_preview_failed")
			return BackupSubmission{}, false
		}
		request = BackupSubmission{Path: selection.Path, Mode: selection.Mode, Authority: selection.Authority}
		if selection.SourceSHA256 != "" {
			request.ExpectedSourceSha256 = &selection.SourceSHA256
		}
	}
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
		case protocol.WireErrorCodeBackupSourceChanged:
			b.applyChangedSource(text)
			return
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
		path := b.path
		if b.restoring {
			path = b.restore.Path()
		}
		kit.BackupField(c, uikit.BackupFieldOptions{
			Label: text("data_path"), Value: &path, BrowseLabel: text("browse_file"),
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
	mode := b.restore.Mode()
	if kit.BackupChoices(c, text("data.import.mode"), &mode, []uikit.SelectOption{
		{Value: "merge", Label: text("data.import.merge")},
		{Value: "replace", Label: text("data.import.replace")},
	}, busy) {
		b.restore.SetMode(mode)
		if b.restore.Ready() {
			b.message = ""
		}
	}
	if mode == "replace" {
		confirmed := b.restore.Confirmed()
		kit.BackupReplaceConfirmation(c, &confirmed, text("native_backup_replace_confirm"), busy || !b.restore.SourceBound())
		b.restore.SetConfirmed(confirmed)
		if b.restore.Ready() && !b.restore.SourceBound() {
			kit.BackupError(c, text("native_backup_source_unverified"))
		}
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
