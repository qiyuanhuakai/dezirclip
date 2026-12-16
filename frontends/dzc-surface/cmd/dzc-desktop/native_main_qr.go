package main

import (
	"context"
	"math"

	"github.com/egoist/mygo"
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
	ui.Watch(form.ZoomGrid, func(grid, _ int) {
		c.Post(func() {
			if n.qr == form && form.ZoomGrid() == grid {
				n.setQRZoom(grid)
			}
		})
	})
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
	if form == nil || n.session == nil || n.qr != form || n.mutating || !n.qrAuthorized(form) {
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
		n.setQRZoom(0)
	}
}

type qrZoomBounds struct{ original, enlarged mygo.Rectangle }

// Only an explicit zoom may temporarily enlarge a compact window. Keep
// three physical pixels per module when the display permits it.
func qrZoomArea(original, work mygo.Rectangle, grid int, scale float64) mygo.Rectangle {
	if grid <= 0 || grid > 185 || scale <= 0 || work.Width <= 0 || work.Height <= 0 {
		return original
	}
	side := min(int(math.Ceil(float64(grid*3)/scale)), work.Width, work.Height)
	if min(original.Width, original.Height) >= side {
		return original
	}
	area := original
	area.Width, area.Height = max(original.Width, side), max(original.Height, side)
	area.X -= (area.Width - original.Width) / 2
	area.Y -= (area.Height - original.Height) / 2
	point := platform.VisiblePosition(area, work, true)
	area.X, area.Y = point.X, point.Y
	return area
}

func (n *nativeMain) setQRZoom(grid int) {
	w := n.window
	if w == nil || w.IsDestroyed() {
		n.qrZoom = nil
		return
	}
	set := func(area mygo.Rectangle) {
		if platform.NativeWayland() {
			w.SetContentSize(area.Width, area.Height)
		} else {
			w.SetContentBounds(area)
		}
	}
	if grid == 0 {
		if zoom := n.qrZoom; zoom != nil {
			current := w.ContentBounds()
			// A subsequent manual resize supersedes our temporary size.
			if current.Width == zoom.enlarged.Width && current.Height == zoom.enlarged.Height {
				set(zoom.original)
			}
			n.qrZoom = nil
		}
		return
	}
	if n.qrZoom != nil || !w.IsVisible() || w.IsMaximized() || toplevelFullScreen(w) {
		return
	}
	original := w.ContentBounds()
	display := mygo.Screen.DisplayMatching(original)
	enlarged := qrZoomArea(original, display.WorkArea, grid, display.ScaleFactor)
	if enlarged != original {
		n.qrZoom = &qrZoomBounds{original, enlarged}
		set(enlarged)
	}
}
