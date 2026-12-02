package main

import (
	"context"

	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/internal/desktop/native"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/internal/desktop/platform"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/uikit"
)

func (n *nativeMain) openQR(row protocol.DesktopEntry, generation uint64) {
	if !n.canOpenHistoryDialog() || generation != n.history.Generation() || !nativeTextToolEntry(row.ContentType) {
		return
	}
	reveal := nativeConcealed(row)
	if reveal && !n.canUseProtectedRow(row) {
		return
	}
	n.resetPreviewSelection()
	n.notice = ""
	session, state := n.session, n.history.State()
	form := native.NewQRDialog(session, protocol.DesktopEntryParams{
		Id: row.Id, ServiceInstanceId: state.ServiceInstanceId, ExpectedEpoch: state.PrivacyEpoch, Reveal: reveal,
	})
	n.qr = form
	form.Load(n.library.reader().HistoryQR, func(apply func()) {
		n.update(session, func() {
			if n.qr == form {
				apply()
			}
		})
	})
}

func (n *nativeMain) qrView(c *ui.Context, kit uikit.Kit, form *native.QRDialog) {
	if !form.View(c, kit, n.text, n.mutating, func() { n.copyQR(form) }) {
		n.closeQR()
	}
}

func (n *nativeMain) copyQR(form *native.QRDialog) {
	if n.session == nil || n.qr != form || !form.Ready() || n.mutating ||
		form.Protected() && !platform.WindowFocused(n.window) {
		return
	}
	session := n.session
	n.mutating = true
	form.Copy(func(ctx context.Context, params protocol.DesktopQrCopyParams) error {
		return n.copyForegroundFallback(ctx, n.library.copyHistoryQR(ctx, params), protocol.MethodDesktopClipboardQrOffer,
			params, params.ServiceInstanceId, params.ExpectedEpoch)
	}, func(apply func()) {
		n.update(session, func() {
			n.mutating = false
			if n.qr == form {
				apply()
			}
		})
	})
}

func (n *nativeMain) closeQR() {
	if form := n.qr; form != nil {
		form.Close()
		n.qr = nil
	}
}
