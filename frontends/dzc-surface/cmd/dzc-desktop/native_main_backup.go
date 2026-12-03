package main

import (
	"context"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/backuprestore"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/internal/desktop/native"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/internal/desktop/platform"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/uikit"
)

func (n *nativeMain) backupAuthority() backuprestore.Authority {
	state := n.history.State()
	return backuprestore.Authority{HostInstanceID: state.ServiceInstanceId, Epoch: state.PrivacyEpoch}
}

func (n *nativeMain) closeBackup() {
	if form := n.backup; form != nil {
		form.Close()
		n.backup = nil
	}
}

func (n *nativeMain) dataSettings(c *ui.Context) {
	n.profileSettings(c)
	ready := n.session != nil && n.history.State().ServiceInstanceId != "" && !n.mutating
	kit := n.mainKit()
	kit.SettingsDataActions(c, func() {
		if kit.SettingsDataAction(c, n.text("data.export.title"), "export", !ready || n.private).Clicked() {
			n.backup = native.NewBackupExportDialog(n.backupAuthority())
			n.notice = ""
		}
		if kit.SettingsDataAction(c, n.text("data.import.title"), "import", !ready || n.private).Clicked() {
			n.backup = native.NewBackupRestoreDialog()
			n.notice = ""
		}
	})
	if n.private {
		ui.Text(c, n.text("native_backup_private")).TextColor(c.Theme().TextMuted).Wrap()
	}
}

func (n *nativeMain) backupView(c *ui.Context, kit uikit.Kit, form *native.BackupDialog) {
	if !form.View(c, kit, n.text, n.mutating, func(title string) { n.chooseBackupFile(form, title) }, func() { n.submitBackup(form) }) {
		n.closeBackup()
	}
}

func (n *nativeMain) chooseBackupFile(form *native.BackupDialog, title string) {
	if n.session == nil || n.backup != form || n.mutating || n.private {
		return
	}
	authority := n.backupAuthority()
	selection, ready := form.BeginSelection(authority)
	if !ready {
		return
	}
	n.mutating = true
	session, window, language := n.session, n.window, n.language()
	endDialog := n.shell.beginNativeDialog(window)
	go func() {
		path, err := native.PickBackupFile(window, title, language.text, selection.Restoring, selection.Encrypted)
		endDialog()
		n.update(session, func() {
			n.mutating = false
			if n.backup != form {
				return
			}
			if window.IsVisible() && !window.IsMinimized() && !window.IsFocused() {
				window.Focus()
			}
			current := n.backupAuthority()
			if selection.Restoring && current != authority {
				return
			}
			if form.FinishSelection(selection, path, current, err, n.text) {
				n.inspectFocusedBackup()
			}
		})
	}()
}

func (n *nativeMain) backupFocusChanged() {
	session, form := n.session, n.backup
	if session == nil || form == nil {
		return
	}
	// GTK focus signals can precede the window-manager/GTK active state.
	// Check after the signal handler returns to the desktop event loop.
	go n.updateIfChanged(session, func() bool {
		if n.backup != form {
			return false
		}
		if !platform.WindowFocused(n.window) {
			return form.ClearPreview()
		}
		n.inspectFocusedBackup()
		return false
	})
}

func (n *nativeMain) inspectFocusedBackup() {
	form, window := n.backup, n.window
	if form == nil || n.session == nil || n.mutating || n.private || window == nil ||
		!window.IsVisible() || !platform.WindowFocused(window) {
		return
	}
	inspection, ok := form.BeginInspection(n.backupAuthority())
	if !ok {
		return
	}
	n.mutating = true
	session, target, library := n.session, inspection.Target(), n.library
	go func() {
		ctx, cancel := context.WithTimeout(session, 2*time.Minute)
		defer cancel()
		result, err := library.InspectBackup(ctx, protocol.BackupPreviewParams{
			Path: target.Path, ServiceInstanceId: target.HostInstanceID, ExpectedEpoch: target.Epoch,
		})
		n.update(session, func() {
			n.mutating = false
			if n.backup == form {
				if !platform.WindowFocused(window) {
					form.ClearPreview()
				}
				form.ApplyInspection(inspection, n.backupAuthority(), result, err, n.text)
				n.inspectFocusedBackup()
			}
		})
	}()
}

func (n *nativeMain) submitBackup(form *native.BackupDialog) {
	if n.session == nil || n.backup != form || n.mutating || n.private {
		return
	}
	request, valid := form.Submission(n.backupAuthority(), n.text)
	if !valid {
		return
	}
	n.mutating = true
	session, library := n.session, n.library
	go func() {
		ctx, cancel := context.WithTimeout(session, 2*time.Minute)
		defer cancel()
		var err error
		var receipt protocol.BackupImportResult
		if request.Export != nil {
			_, err = library.ExportBackupOwned(ctx, request.Export.Params())
		} else {
			receipt, err = library.ImportBackup(ctx, protocol.BackupImportParams{
				Path: request.Path, Mode: request.Mode, Passphrase: request.Passphrase,
				ServiceInstanceId: request.Authority.HostInstanceID, ExpectedEpoch: request.Authority.Epoch,
				ExpectedSourceSha256: request.ExpectedSourceSha256,
			})
		}
		n.update(session, func() {
			n.mutating = false
			if n.backup != form {
				return
			}
			current := n.backupAuthority()
			if request.Export != nil {
				if form.FinishExport(request.Export, current, err) {
					n.closeBackup()
					n.notice = n.text("data.export.success")
				}
				return
			}
			if current != request.Authority {
				return
			}
			if err != nil {
				form.ApplyFailure(err, n.text)
				return
			}
			n.closeBackup()
			n.notice = n.text("data.import.success")
			if receipt.Skipped != 0 {
				n.notice = strings.NewReplacer(
					"{imported}", strconv.FormatUint(receipt.Imported, 10),
					"{skipped}", strconv.FormatUint(receipt.Skipped, 10),
				).Replace(n.text("data.import.result"))
			}
		})
	}()
}
