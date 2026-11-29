package native

import (
	"context"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/uikit"
)

// QRDialog owns the preview and cancellation for one authorized clipboard entry.
// Its state is changed on the UI thread. Callbacks post worker results to that thread.
type QRDialog struct {
	ctx      context.Context
	cancel   context.CancelFunc
	request  protocol.DesktopQrCopyParams
	open     bool
	loading  bool
	image    ui.ImageSource
	summary  string
	feedback qrFeedback
}

type qrFeedback uint8

const (
	qrNoFeedback qrFeedback = iota
	qrPreviewUnavailable
	qrCopyFailed
	qrCopied
)

func NewQRDialog(session context.Context, entry protocol.DesktopEntryParams) *QRDialog {
	ctx, cancel := context.WithCancel(session)
	return &QRDialog{
		ctx: ctx, cancel: cancel, open: true, loading: true,
		request: protocol.DesktopQrCopyParams{
			Id: entry.Id, ServiceInstanceId: entry.ServiceInstanceId,
			ExpectedEpoch: entry.ExpectedEpoch, Reveal: entry.Reveal,
		},
	}
}

func (d *QRDialog) Protected() bool { return d.request.Reveal }

func (d *QRDialog) Load(read func(context.Context, protocol.DesktopEntryParams) (protocol.DesktopQrPreview, error), post func(func())) {
	entry := protocol.DesktopEntryParams{
		Id: d.request.Id, ServiceInstanceId: d.request.ServiceInstanceId,
		ExpectedEpoch: d.request.ExpectedEpoch, Reveal: d.request.Reveal,
	}
	go func() {
		ctx, cancel := context.WithTimeout(d.ctx, 4*time.Second)
		defer cancel()
		preview, err := read(ctx, entry)
		var image ui.ImageSource
		if err == nil && ctx.Err() == nil {
			image = PreviewImage(preview.Image)
		}
		post(func() {
			if d.ctx.Err() != nil {
				return
			}
			d.loading = false
			if image == nil {
				d.feedback = qrPreviewUnavailable
				return
			}
			d.image, d.summary, d.request.ContentSha256 = image, preview.Summary, preview.ContentSha256
		})
	}()
}

func (d *QRDialog) Ready() bool { return d.image != nil && d.ctx.Err() == nil }

func (d *QRDialog) Copy(write func(context.Context, protocol.DesktopQrCopyParams) error, post func(func())) {
	request := d.request
	d.feedback = qrNoFeedback
	go func() {
		ctx, cancel := context.WithTimeout(d.ctx, 5*time.Second)
		defer cancel()
		err := write(ctx, request)
		post(func() {
			if d.ctx.Err() != nil {
				return
			}
			if err != nil {
				d.feedback = qrCopyFailed
				return
			}
			d.feedback = qrCopied
		})
	}()
}

func (d *QRDialog) View(c *ui.Context, kit uikit.Kit, text func(string, ...string) string, busy bool, copy func()) bool {
	title := text("native_qr_code")
	kit.Dialog(c, &d.open, title, "", busy, func() {
		if d.loading {
			ui.Text(c, text("common_loading"))
		}
		if d.image != nil {
			width, height := c.Size()
			size := max(48, min(256, width-72, height-175))
			ui.Box(c).FillWidth().Height(size).Center().Children(func() {
				ui.Image(c, d.image).Size(size, size).Fit(ui.Contain).Label(title)
			})
			ui.Text(c, d.summary).TextColor(c.Theme().TextMuted).Wrap()
		}
		switch d.feedback {
		case qrPreviewUnavailable:
			ui.Text(c, text("native_qr_unavailable")).TextColor(c.Theme().Danger).Wrap()
		case qrCopyFailed:
			ui.Text(c, text("native_qr_copy_failed")).TextColor(c.Theme().Danger).Wrap()
		case qrCopied:
			ui.Text(c, text("tag_copied")).TextColor(c.Theme().TextMuted).Wrap()
		}
		ui.Row(c).Gap(6).Wrap().Justify(ui.End).Children(func() {
			if kit.Button(c, uikit.ButtonOptions{Label: text("common_close"), Disabled: busy}).Clicked() {
				d.open = false
			}
			if kit.Button(c, uikit.ButtonOptions{
				Label: text("native_qr_copy_svg"), Primary: true, Disabled: !d.Ready() || busy,
			}).Clicked() {
				copy()
			}
		})
	})
	return d.open
}

func (d *QRDialog) Close() {
	d.cancel()
	d.open = false
	d.image, d.summary, d.request.ContentSha256 = nil, "", ""
}
