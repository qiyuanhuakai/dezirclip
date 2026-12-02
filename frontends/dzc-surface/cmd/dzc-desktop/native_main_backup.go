package main

import (
	"context"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/internal/desktop/native"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/internal/desktop/platform"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/uikit"
)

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
			n.backup = native.NewBackupDialog(false)
			n.notice = ""
		}
		if kit.SettingsDataAction(c, n.text("data.import.title"), "import", !ready || n.private).Clicked() {
			n.backup = native.NewBackupDialog(true)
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
	n.mutating = true
	session, window, language := n.session, n.window, n.language()
	restoring, encrypted := form.BeginSelection()
	n.shell.dock.dialogs.Add(1)
	go func() {
		path, err := native.PickBackupFile(window, title, language.text, restoring, encrypted)
		n.shell.dock.dialogs.Add(-1)
		n.update(session, func() {
			n.mutating = false
			if n.backup != form {
				return
			}
			selected := form.SelectFile(path, err, n.text)
			if window.IsVisible() && !window.IsMinimized() && !window.IsFocused() {
				window.Focus()
			}
			if selected {
				n.inspectFocusedBackup()
			}
		})
	}()
}

func (n *nativeMain) inspectFocusedBackup() {
	form, window := n.backup, n.window
	if form == nil || n.session == nil || n.mutating || n.private || window == nil ||
		!window.IsVisible() || !platform.WindowFocused(window) {
		return
	}
	path := form.BeginInspection()
	if path == "" {
		return
	}
	n.mutating = true
	session, epoch := n.session, n.history.State().PrivacyEpoch
	go func() {
		ctx, cancel := context.WithTimeout(session, 8*time.Second)
		defer cancel()
		inspection, err := n.library.InspectBackup(ctx, epoch, path)
		n.update(session, func() {
			n.mutating = false
			if n.backup == form && n.history.State().PrivacyEpoch == epoch {
				form.ApplyInspection(inspection, err, n.text)
			}
		})
	}()
}

func (n *nativeMain) submitBackup(form *native.BackupDialog) {
	if n.session == nil || n.backup != form || n.mutating || n.private {
		return
	}
	request, valid := form.Submission(n.text)
	if !valid {
		return
	}
	n.mutating = true
	session, epoch, restoring := n.session, n.history.State().PrivacyEpoch, form.Restoring()
	go func() {
		ctx, cancel := context.WithTimeout(session, 2*time.Minute)
		defer cancel()
		var err error
		var receipt protocol.BackupImportResult
		if restoring {
			receipt, err = n.library.ImportBackup(ctx, epoch, request.Path, request.Mode, request.Passphrase)
		} else {
			_, err = n.library.ExportBackup(ctx, epoch, request.Path, request.Format, request.Passphrase)
		}
		n.update(session, func() {
			n.mutating = false
			if n.backup != form {
				return
			}
			if err != nil {
				form.ApplyFailure(err, n.text)
				return
			}
			n.closeBackup()
			n.notice = n.text("data.export.success")
			if restoring {
				n.notice = n.text("data.import.success")
				if receipt.Skipped != 0 {
					n.notice = strings.NewReplacer(
						"{imported}", strconv.FormatUint(receipt.Imported, 10),
						"{skipped}", strconv.FormatUint(receipt.Skipped, 10),
					).Replace(n.text("data.import.result"))
				}
			}
		})
	}()
}
