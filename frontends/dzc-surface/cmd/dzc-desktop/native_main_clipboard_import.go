package main

import (
	"context"
	"time"

	"github.com/egoist/mygo"
	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/clipboardimport"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/internal/desktop/application"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/internal/desktop/platform"
)

func (n *nativeMain) canImportClipboard() bool {
	return n.clipboardImport && !n.private && n.session != nil && !n.historyCovered()
}

func (n *nativeMain) importForegroundClipboard() {
	session, window, state := n.session, n.window, n.history.State()
	request := n.clipboardImporter.Begin(state, n.canImportClipboard())
	if request == nil {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(session, 4*time.Second)
		defer cancel()
		stored, err := application.ImportForegroundClipboard(ctx, n.library.owner, state, func() ([]protocol.ClipboardRepresentation, error) {
			var formats []protocol.ClipboardRepresentation
			var readErr error
			mygo.RunOnMain(func() {
				if ctx.Err() == nil && n.session == session &&
					n.clipboardImporter.Current(request, n.history.State(), n.canImportClipboard()) {
					formats, readErr = platform.ReadForegroundClipboard(window)
				}
			})
			return formats, readErr
		})
		n.update(session, func() {
			switch n.clipboardImporter.Finish(request, n.history.State(), n.canImportClipboard(), stored, err) {
			case clipboardimport.Protected:
				n.notice = n.text("wayland_import_clipboard_protected")
			case clipboardimport.Failed:
				n.notice = n.text("wayland_import_clipboard_failed")
			case clipboardimport.Saved:
				n.notice = n.text("wayland_import_clipboard_saved")
			case clipboardimport.Empty:
				n.notice = n.text("wayland_import_clipboard_empty")
			}
		})
	}()
}
