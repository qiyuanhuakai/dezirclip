package native

import (
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/backupexport"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/backuprestore"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/controls"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/uikit"
)

// BackupDialog adapts the export and restore controllers to the native window.
type BackupDialog struct {
	open, restoring bool
	export          backupexport.Controller
	restore         backuprestore.Controller
}

type BackupSubmission struct {
	Import *backuprestore.Submission
	Export *backupexport.Submission
}

type BackupFileSelection struct {
	Restoring, Encrypted bool
	restore              *backuprestore.Selection
	export               *backupexport.Selection
}

func exportAuthority(authority backuprestore.Authority) protocol.LibraryStateParams {
	return protocol.LibraryStateParams{ServiceInstanceId: authority.HostInstanceID, ExpectedEpoch: authority.Epoch}
}

func NewBackupRestoreDialog() *BackupDialog {
	return &BackupDialog{open: true, restoring: true}
}

func NewBackupExportDialog(authority backuprestore.Authority) *BackupDialog {
	return &BackupDialog{open: true, export: backupexport.New(exportAuthority(authority))}
}

func (b *BackupDialog) ClearPreview() bool { return b.restore.HidePreview() }

func (b *BackupDialog) Close() {
	b.open = false
	b.export.Retire()
	b.restore.Retire()
}

func (b *BackupDialog) Encrypted() bool {
	if b.restoring {
		return b.restore.Encrypted()
	}
	return b.export.View().Format == "encrypted"
}

func (b *BackupDialog) CanSubmit() bool {
	if b.restoring {
		return b.open && b.restore.CanSubmit()
	}
	return b.open && b.export.CanSubmit()
}

func (b *BackupDialog) BeginSelection(authority backuprestore.Authority) (BackupFileSelection, bool) {
	if b.restoring {
		selection := b.restore.BeginSelection(authority)
		return BackupFileSelection{Restoring: true, restore: selection}, selection != nil
	}
	selection := b.export.BeginSelection(exportAuthority(authority))
	if selection == nil {
		return BackupFileSelection{}, false
	}
	return BackupFileSelection{Encrypted: selection.Encrypted(), export: selection}, true
}

func (b *BackupDialog) FinishSelection(selection BackupFileSelection, path string, authority backuprestore.Authority, err error) bool {
	if selection.Restoring {
		return b.restore.FinishSelection(selection.restore, authority, path, err)
	}
	b.export.FinishSelection(selection.export, exportAuthority(authority), path, err)
	return false
}

func (b *BackupDialog) BeginInspection(authority backuprestore.Authority) (backuprestore.Inspection, bool) {
	return b.restore.BeginInspection(authority)
}

func (b *BackupDialog) FinishInspection(request backuprestore.Inspection, authority backuprestore.Authority, result protocol.BackupInspection, err error) {
	b.restore.FinishInspection(request, authority, result, err)
}

func (b *BackupDialog) Submission(authority backuprestore.Authority) (BackupSubmission, bool) {
	if !b.open {
		return BackupSubmission{}, false
	}
	if b.restoring {
		restore := b.restore.BeginImport(authority)
		return BackupSubmission{Import: restore}, restore != nil
	}
	export := b.export.BeginExport(exportAuthority(authority))
	return BackupSubmission{Export: export}, export != nil
}

func (b *BackupDialog) FinishImport(request *backuprestore.Submission, authority backuprestore.Authority, err error) bool {
	return b.restore.FinishImport(request, authority, err)
}

func (b *BackupDialog) FinishExport(request *backupexport.Submission, authority backuprestore.Authority, err error) bool {
	return b.export.FinishExport(request, exportAuthority(authority), err)
}

func (b *BackupDialog) View(c *ui.Context, kit uikit.Kit, text func(string, ...string) string, busy bool, browse func(string), submit func()) bool {
	busy = busy || b.export.Busy() || b.restore.Busy()
	title := text("data.export.title")
	if b.restoring {
		title = text("data.import.title")
	}
	kit.DialogView(c, &b.open, uikit.DialogViewOptions{Title: title, Busy: busy, Layout: uikit.ScrollableDialog}, func() {
		if b.restoring {
			b.importFields(c, kit, text, busy)
		} else {
			b.exportFields(c, kit, text, busy)
		}
		path := b.export.View().Path
		if b.restoring {
			path = b.restore.Path()
		}
		kit.BackupField(c, uikit.BackupFieldOptions{
			Label: text("data.backup.file"), Value: &path, BrowseLabel: text("browse_file"),
			ReadOnly: true, Disabled: busy, OnBrowse: func() { browse(title) },
		})
		message := b.exportMessage(text)
		if b.restoring {
			if b.restore.Encrypted() {
				passphrase := b.restore.Passphrase()
				var passphraseError string
				if b.restore.PassphraseMissing() {
					passphraseError = text("native_backup_password_required")
				}
				backupPassword(c, kit, &passphrase, text("data.import.passphrase_prompt"), passphraseError, busy)
				b.restore.SetPassphrase(passphrase)
			}
			if preview := b.restore.Preview(); len(preview) != 0 {
				kit.BackupPreview(c, text("data.import.preview"), preview)
			}
			message = b.importMessage(text)
		}
		if message != "" {
			kit.BackupError(c, message)
		}
	}, func() {
		label := title
		if busy {
			label = text("processing")
		}
		kit.DialogActions(c, uikit.ScrollableDialog, controls.DialogActionsOptions{
			CancelLabel: text("cancel"), ConfirmLabel: label, Busy: busy, ConfirmDisabled: !b.CanSubmit(),
			OnCancel: func() { b.open = false }, OnConfirm: submit,
		})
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
	view := b.export.View()
	if kit.BackupChoices(c, text("data.export.choose_format"), &view.Format, []uikit.SelectOption{
		{Value: "json", Label: text("data.export.json")},
		{Value: "encrypted", Label: text("data.export.encrypted")},
	}, busy) {
		b.export.SetFormat(view.Format)
		view = b.export.View()
	}
	if view.Format == "encrypted" {
		var passphraseError, confirmationError string
		if view.PassphraseError {
			passphraseError = text("data.export.passphrase_too_short")
		}
		if view.ConfirmationError {
			confirmationError = text("data.export.passphrase_mismatch")
		}
		backupPassword(c, kit, &view.Passphrase, text("data.export.passphrase_prompt"), passphraseError, busy)
		backupPassword(c, kit, &view.Confirmation, text("data.export.confirm_passphrase"), confirmationError, busy)
		b.export.SetPassphrases(view.Passphrase, view.Confirmation)
	}
}

func (b *BackupDialog) importMessage(text func(string, ...string) string) string {
	switch b.restore.Failure() {
	case backuprestore.PickerFailed:
		return text("native_backup_picker_failed")
	case backuprestore.PreviewFailed:
		return text("native_backup_preview_failed")
	case backuprestore.ImportFailed:
		return text("native_backup_import_failed")
	case backuprestore.SourceChanged:
		return text("native_backup_source_changed")
	case backuprestore.PrivateSession:
		return text("native_backup_private")
	default:
		return ""
	}
}

func (b *BackupDialog) exportMessage(text func(string, ...string) string) string {
	switch b.export.View().Failure {
	case backupexport.PickerFailed:
		return text("native_backup_picker_failed")
	case backupexport.ExportFailed:
		return text("native_backup_export_failed")
	case backupexport.PrivateSession:
		return text("native_backup_private")
	case backupexport.ProtectedContent:
		return text("native_backup_protected_export")
	default:
		return ""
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
