package native

import (
	"slices"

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
	restoring    bool
	export       backupexport.Controller
	restore      backuprestore.Controller
	open         *ui.Signal[bool]
	busy         *ui.Signal[bool]
	canSubmit    *ui.Signal[bool]
	choice       *ui.Signal[string]
	path         *ui.Signal[string]
	passphrase   *ui.Signal[string]
	repeated     *ui.Signal[string]
	confirmed    *ui.Signal[bool]
	presentation *ui.Signal[backupPresentation]
	preview      *ui.Signal[[]string]
}

type backupPresentation struct {
	ready, sourceBound, encrypted                         bool
	passphraseMissing, passphraseError, confirmationError bool
	importFailure                                         backuprestore.Failure
	exportFailure                                         backupexport.Failure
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

func newBackupDialog(restoring bool) *BackupDialog {
	return &BackupDialog{
		restoring: restoring,
		open:      ui.NewSignal(true), busy: ui.NewSignal(false), canSubmit: ui.NewSignal(false),
		choice: ui.NewSignal(""), path: ui.NewSignal(""), passphrase: ui.NewSignal(""),
		repeated: ui.NewSignal(""), confirmed: ui.NewSignal(false),
		presentation: ui.NewSignal(backupPresentation{}), preview: ui.NewSignalFunc([]string(nil), slices.Equal),
	}
}

func NewBackupRestoreDialog() *BackupDialog {
	dialog := newBackupDialog(true)
	dialog.syncBindings()
	return dialog
}

func NewBackupExportDialog(authority backuprestore.Authority) *BackupDialog {
	dialog := newBackupDialog(false)
	dialog.export = backupexport.New(exportAuthority(authority))
	dialog.syncBindings()
	return dialog
}

func (b *BackupDialog) syncBindings() {
	view := b.export.View()
	b.busy.Set(b.export.Busy() || b.restore.Busy())
	if b.restoring {
		b.choice.Set(b.restore.Mode())
		b.path.Set(b.restore.Path())
		b.passphrase.Set(b.restore.Passphrase())
		b.confirmed.Set(b.restore.Confirmed())
	} else {
		b.choice.Set(view.Format)
		b.path.Set(view.Path)
		b.passphrase.Set(view.Passphrase)
		b.repeated.Set(view.Confirmation)
	}
	b.canSubmit.Set(b.CanSubmit())
	b.presentation.Set(backupPresentation{
		ready: b.restore.Ready(), sourceBound: b.restore.SourceBound(), encrypted: b.restore.Encrypted(),
		passphraseMissing: b.restore.PassphraseMissing(), passphraseError: view.PassphraseError, confirmationError: view.ConfirmationError,
		importFailure: b.restore.Failure(), exportFailure: view.Failure,
	})
	b.preview.Set(b.restore.Preview())
}

func (b *BackupDialog) Open() bool { return b.open.Get() }

func (b *BackupDialog) ClearPreview() bool {
	hidden := b.restore.HidePreview()
	b.preview.Set(nil)
	return hidden
}

func (b *BackupDialog) Close() {
	b.open.Set(false)
	b.export.Retire()
	b.restore.Retire()
	b.syncBindings()
}

func (b *BackupDialog) Encrypted() bool {
	if b.restoring {
		return b.restore.Encrypted()
	}
	return b.export.View().Format == "encrypted"
}

func (b *BackupDialog) CanSubmit() bool {
	if b.restoring {
		return b.open.Get() && b.restore.CanSubmit()
	}
	return b.open.Get() && b.export.CanSubmit()
}

func (b *BackupDialog) BeginSelection(authority backuprestore.Authority) (BackupFileSelection, bool) {
	defer b.syncBindings()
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
	defer b.syncBindings()
	if selection.Restoring {
		return b.restore.FinishSelection(selection.restore, authority, path, err)
	}
	b.export.FinishSelection(selection.export, exportAuthority(authority), path, err)
	return false
}

func (b *BackupDialog) BeginInspection(authority backuprestore.Authority) (backuprestore.Inspection, bool) {
	defer b.syncBindings()
	return b.restore.BeginInspection(authority)
}

func (b *BackupDialog) FinishInspection(request backuprestore.Inspection, authority backuprestore.Authority, result protocol.BackupInspection, err error) {
	defer b.syncBindings()
	b.restore.FinishInspection(request, authority, result, err)
}

func (b *BackupDialog) Submission(authority backuprestore.Authority) (BackupSubmission, bool) {
	defer b.syncBindings()
	if !b.open.Get() {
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
	defer b.syncBindings()
	return b.restore.FinishImport(request, authority, err)
}

func (b *BackupDialog) FinishExport(request *backupexport.Submission, authority backuprestore.Authority, err error) bool {
	defer b.syncBindings()
	return b.export.FinishExport(request, exportAuthority(authority), err)
}

func (b *BackupDialog) View(c *ui.Context, kit uikit.Kit, text func(string, ...string) string, busy bool, browse func(string), submit func()) bool {
	isBusy := func() bool { return busy || b.busy.Get() }
	title := text("data.export.title")
	if b.restoring {
		title = text("data.import.title")
	}
	kit.DialogView(c, b.open, uikit.DialogViewOptions{Title: title, Busy: isBusy, Layout: uikit.ScrollableDialog}, func() {
		if b.restoring {
			b.importFields(c, kit, text, isBusy)
		} else {
			b.exportFields(c, kit, text, isBusy)
		}
		ui.DynamicOn(isBusy, func(disabled bool) {
			kit.BackupField(c, uikit.BackupFieldOptions{
				Label: text("data.backup.file"), Value: b.path, BrowseLabel: text("browse_file"), ReadOnly: true,
				Disabled: disabled, OnBrowse: func() {
					if !isBusy() {
						browse(title)
					}
				},
			})
		})
		if b.restoring {
			ui.Show(func() bool { return b.presentation.Get().encrypted }, func() {
				ui.Dynamic(func() {
					var passphraseError string
					if b.presentation.Get().passphraseMissing {
						passphraseError = text("native_backup_password_required")
					}
					backupPassword(c, kit, b.passphrase, text("data.import.passphrase_prompt"), passphraseError, isBusy(), func() {
						b.restore.SetPassphrase(b.passphrase.Get())
						b.syncBindings()
					})
				})
			})
			ui.Dynamic(func() { kit.BackupPreview(c, text("data.import.preview"), b.preview.Get()) })
		}
		ui.Dynamic(func() {
			message := b.exportMessage(text)
			if b.restoring {
				message = b.importMessage(text)
			}
			if message != "" {
				kit.BackupError(c, message)
			}
		})
	}, func() {
		ui.DynamicOn(isBusy, func(active bool) {
			label := title
			if active {
				label = text("processing")
			}
			kit.DialogActions(c, uikit.ScrollableDialog, controls.DialogActionsOptions{
				CancelLabel: text("cancel"), ConfirmLabel: label, Busy: isBusy,
				ConfirmDisabled: func() bool { return !b.canSubmit.Get() },
				OnCancel:        func() { b.open.Set(false) },
				OnConfirm: func() {
					if !isBusy() && b.CanSubmit() {
						submit()
					}
				},
			})
		})
	})
	return b.open.Get()
}

func (b *BackupDialog) importFields(c *ui.Context, kit uikit.Kit, text func(string, ...string) string, isBusy func() bool) {
	ui.DynamicOn(isBusy, func(disabled bool) {
		kit.BackupChoices(c, text("data.import.mode"), b.choice, []uikit.SelectOption{
			{Value: "merge", Label: text("data.import.merge")},
			{Value: "replace", Label: text("data.import.replace")},
		}, disabled, func() {
			b.restore.SetMode(b.choice.Get())
			b.syncBindings()
		})
	})
	ui.Show(func() bool { return b.choice.Get() == "replace" }, func() {
		ui.Dynamic(func() {
			source := b.presentation.Get()
			kit.BackupReplaceConfirmation(c, b.confirmed, text("native_backup_replace_confirm"), isBusy() || !source.sourceBound).
				OnChange(func() {
					b.restore.SetConfirmed(b.confirmed.Get())
					b.syncBindings()
				})
			if source.ready && !source.sourceBound {
				kit.BackupError(c, text("native_backup_source_unverified"))
			}
		})
	})
}

func (b *BackupDialog) exportFields(c *ui.Context, kit uikit.Kit, text func(string, ...string) string, isBusy func() bool) {
	ui.DynamicOn(isBusy, func(disabled bool) {
		kit.BackupChoices(c, text("data.export.choose_format"), b.choice, []uikit.SelectOption{
			{Value: "json", Label: text("data.export.json")},
			{Value: "encrypted", Label: text("data.export.encrypted")},
		}, disabled, func() {
			b.export.SetFormat(b.choice.Get())
			b.syncBindings()
		})
	})
	ui.Show(func() bool { return b.choice.Get() == "encrypted" }, func() {
		ui.Dynamic(func() {
			view := b.presentation.Get()
			var passphraseError, confirmationError string
			if view.passphraseError {
				passphraseError = text("data.export.passphrase_too_short")
			}
			if view.confirmationError {
				confirmationError = text("data.export.passphrase_mismatch")
			}
			update := func() {
				b.export.SetPassphrases(b.passphrase.Get(), b.repeated.Get())
				b.syncBindings()
			}
			backupPassword(c, kit, b.passphrase, text("data.export.passphrase_prompt"), passphraseError, isBusy(), update)
			backupPassword(c, kit, b.repeated, text("data.export.confirm_passphrase"), confirmationError, isBusy(), update)
		})
	})
}

func (b *BackupDialog) importMessage(text func(string, ...string) string) string {
	switch b.presentation.Get().importFailure {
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
	switch b.presentation.Get().exportFailure {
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

func backupPassword(c *ui.Context, kit uikit.Kit, value *ui.Signal[string], label, message string, busy bool, onChange func()) {
	kit.BackupField(c, uikit.BackupFieldOptions{Label: label, Value: value, Placeholder: "••••••••••••",
		Error: message, Password: true, Disabled: busy, OnChange: onChange})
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
