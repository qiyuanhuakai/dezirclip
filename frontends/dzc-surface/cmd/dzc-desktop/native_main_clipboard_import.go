package main

import (
	"context"
	"time"

	"github.com/egoist/mygo"
	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/internal/desktop/application"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/internal/desktop/platform"
)

func (n *nativeMain) importForegroundClipboard() {
	if n.session == nil || n.private || n.importingClipboard || !n.clipboardImport {
		return
	}
	n.importingClipboard = true
	session, window, state := n.session, n.window, n.history.State()
	go func() {
		ctx, cancel := context.WithTimeout(session, 4*time.Second)
		defer cancel()
		stored, err := application.ImportForegroundClipboard(ctx, n.library.owner, state, func() ([]protocol.ClipboardRepresentation, error) {
			var formats []protocol.ClipboardRepresentation
			var readErr error
			mygo.RunOnMain(func() {
				if ctx.Err() == nil && n.session == session && !n.private {
					formats, readErr = platform.ReadForegroundClipboard(window)
				}
			})
			return formats, readErr
		})
		n.update(session, func() {
			n.importingClipboard = false
			switch {
			case err != nil && err.Error() == "SensitiveAccessDenied":
				n.notice = n.text("wayland_import_clipboard_protected")
			case err != nil:
				n.notice = n.text("wayland_import_clipboard_failed")
			case stored:
				n.notice = n.text("wayland_import_clipboard_saved")
			default:
				n.notice = n.text("wayland_import_clipboard_empty")
			}
		})
	}()
}
