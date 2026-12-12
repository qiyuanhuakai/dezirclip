package main

import (
	"context"

	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/historyhost"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/qrpreview"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/texttransform"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/internal/desktop/native"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/internal/desktop/platform"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/patterns"
)

func (n *nativeMain) openQR(row protocol.DesktopEntry, generation uint64) {
	if !n.canOpenHistoryDialog() || generation != n.history.Generation() || !texttransform.TextEntry(row.ContentType) {
		return
	}
	reveal := nativeConcealed(row)
	if reveal && !n.canUseProtectedRow(row) {
		return
	}
	n.focusForInteraction()
	n.resetPreviewSelection()
	n.notice = ""
	session, state := n.session, n.history.State()
	form := native.NewQRDialog(qrpreview.New(session, protocol.DesktopEntryParams{
		Id: row.Id, ServiceInstanceId: state.ServiceInstanceId, ExpectedEpoch: state.PrivacyEpoch, Reveal: reveal,
	}))
	n.qr = form
	form.Load(n.library.reader().HistoryQR, func(apply func()) {
		n.updateDialog(session, func() {
			if n.qr != form {
				return
			}
			if !n.qrAuthorized(form) {
				n.closeQR()
				return
			}
			apply()
		})
	})
}

func (n *nativeMain) qrView(c *ui.Context, kit *patterns.Dialogs, form *native.QRDialog) {
	recipe := n.portableThemeKit()
	ui.DynamicOn(form.Open, func(open bool) {
		if n.qr != form {
			return
		}
		if !open || !n.qrAuthorized(form) || !form.View(c, kit, recipe, n.text, n.mutating, func() { n.copyQR(form) }) {
			n.closeQR()
		}
	})
}

func (n *nativeMain) qrAuthorized(form *native.QRDialog) bool {
	return form.Controller.BoundTo(n.history.State()) && (!form.Protected() || platform.WindowFocused(n.window))
}

func (n *nativeMain) copyQR(form *native.QRDialog) {
	if n.session == nil || n.qr != form || n.mutating || !n.qrAuthorized(form) {
		return
	}
	session := n.session
	n.mutating = form.Controller.Copy(func(ctx context.Context, params protocol.DesktopQrCopyParams) error {
		return historyhost.QRResult(n.copyForegroundFallback(ctx, n.library.CopyHistoryQR(ctx, params), protocol.MethodDesktopClipboardQrOffer,
			params, params.ServiceInstanceId, params.ExpectedEpoch))
	}, func(apply func()) {
		n.updateDialog(session, func() {
			n.mutating = false
			if n.qr != form {
				return
			}
			if !n.qrAuthorized(form) {
				n.closeQR()
				return
			}
			apply()
			form.Publish()
		})
	})
	form.Publish()
}

func (n *nativeMain) closeQR() {
	if form := n.qr; form != nil {
		n.qr = nil
		form.Close()
	}
}
