package native

import (
	"errors"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/dezirclip/clients/go/client"
	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/backupexport"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/backuprestore"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/uikit"
)

// BackupDialog adapts the export and restore controllers to the native window.
type BackupDialog struct {
	open, restoring bool
	export          backupexport.Controller
	restore         backuprestore.Controller
	passphrase      string
	passphraseError string
	message         string
	preview         []protocol.BackupPreviewRow
	previewAllowed  bool
	resumePreview   bool
}

type BackupSubmission struct {
	Path, Mode           string
	Passphrase           *string
	Authority            backuprestore.Authority
	ExpectedSourceSha256 *string
	Export               *backupexport.Submission
}

type BackupFileSelection struct {
	Restoring, Encrypted bool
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

func (b *BackupDialog) ClearPreview() bool {
	hadPreview := len(b.preview) != 0
	b.resumePreview = b.resumePreview || hadPreview || b.previewAllowed
	b.preview, b.previewAllowed = nil, false
	return hadPreview
}

func (b *BackupDialog) Close() {
	b.ClearPreview()
	b.open, b.passphrase = false, ""
	b.resumePreview = false
	b.export.Retire()
	b.restore = backuprestore.Controller{}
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
		b.message = ""
		return BackupFileSelection{Restoring: true}, true
	}
	selection := b.export.BeginSelection(exportAuthority(authority))
	if selection == nil {
		return BackupFileSelection{}, false
	}
	return BackupFileSelection{Encrypted: selection.Encrypted(), export: selection}, true
}

func (b *BackupDialog) FinishSelection(selection BackupFileSelection, path string, authority backuprestore.Authority, err error, text func(string, ...string) string) bool {
	if selection.Restoring {
		return b.SelectFile(path, authority, err, text)
	}
	b.export.FinishSelection(selection.export, exportAuthority(authority), path, err)
	return false
}

func (b *BackupDialog) FinishExport(request *backupexport.Submission, authority backuprestore.Authority, err error) bool {
	return b.export.FinishExport(request, exportAuthority(authority), err)
}

// SelectFile reports whether the selected file needs to be inspected.
func (b *BackupDialog) SelectFile(path string, authority backuprestore.Authority, err error, text func(string, ...string) string) bool {
	if err != nil {
		b.message = text("native_backup_picker_failed")
		return false
	}
	if !b.restoring || path == "" {
		return false
	}
	b.ClearPreview()
	b.resumePreview = false
	b.restore.Select(backuprestore.Target{Path: path, Authority: authority})
	b.passphrase, b.passphraseError = "", ""
	return true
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
	if !b.restoring {
		export := b.export.BeginExport(exportAuthority(authority))
		return BackupSubmission{Export: export}, export != nil
	}
	b.passphraseError, b.message = "", ""
	selection, ok := b.restore.Submission(authority)
	if !ok {
		b.message = text("native_backup_preview_failed")
		return BackupSubmission{}, false
	}
	request := BackupSubmission{Path: selection.Path, Mode: selection.Mode, Authority: selection.Authority}
	if selection.SourceSHA256 != "" {
		request.ExpectedSourceSha256 = &selection.SourceSHA256
	}
	if b.restore.Encrypted() {
		if b.passphrase == "" {
			b.passphraseError = text("native_backup_password_required")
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
		}
	}
	b.message = text("native_backup_import_failed")
}

func (b *BackupDialog) View(c *ui.Context, kit uikit.Kit, text func(string, ...string) string, busy bool, browse func(string), submit func()) bool {
	busy = busy || b.export.Busy()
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
		path := b.export.View().Path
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
		message := b.message
		if !b.restoring {
			message = b.exportMessage(text)
		}
		if message != "" {
			kit.BackupError(c, message)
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
