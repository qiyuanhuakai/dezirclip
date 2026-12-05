package native

import (
	"context"
	"errors"

	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/qrpreview"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/uikit"
)

// QRDialog adapts the QR controller to MyGo's presentation and image decoder.
type QRDialog struct {
	Controller *qrpreview.Controller
	open       bool
	image      ui.ImageSource
}

func NewQRDialog(controller *qrpreview.Controller) *QRDialog {
	return &QRDialog{Controller: controller, open: true}
}

func (d *QRDialog) Protected() bool { return d.Controller.Protected() }

func (d *QRDialog) Load(read func(context.Context, protocol.DesktopEntryParams) (protocol.DesktopQrPreview, error), post func(func())) {
	var image ui.ImageSource
	d.Controller.Load(func(ctx context.Context, entry protocol.DesktopEntryParams) (protocol.DesktopQrPreview, error) {
		preview, err := read(ctx, entry)
		if err != nil {
			return protocol.DesktopQrPreview{}, err
		}
		if ctx.Err() != nil {
			return protocol.DesktopQrPreview{}, ctx.Err()
		}
		image = PreviewImage(preview.Image)
		if image == nil {
			return protocol.DesktopQrPreview{}, errors.New("QR preview could not be decoded")
		}
		return preview, nil
	}, func(apply func() bool) {
		post(func() {
			if apply() {
				d.image = image
			}
		})
	})
}

func (d *QRDialog) View(c *ui.Context, kit uikit.Kit, text func(string, ...string) string, busy bool, copy func()) bool {
	state := d.Controller.State()
	busy = busy || state.Copying
	title := text("native_qr_code")
	kit.DialogView(c, &d.open, uikit.DialogViewOptions{Title: title, Busy: busy}, func() {
		if state.Loading {
			ui.Text(c, text("common_loading"))
		}
		if d.image != nil {
			width, height := c.Size()
			size := max(48, min(256, width-72, height-175))
			ui.Box(c).FillWidth().Height(size).Center().Children(func() {
				ui.Image(c, d.image).Size(size, size).Fit(ui.Contain).Label(title)
			})
			ui.Text(c, state.Preview.Summary).TextColor(c.Theme().TextMuted).Wrap()
		}
		switch state.Feedback {
		case qrpreview.Unavailable:
			ui.Text(c, text("native_qr_unavailable")).TextColor(c.Theme().Danger).Wrap()
		case qrpreview.CopyFailed, qrpreview.Changed:
			ui.Text(c, text("native_qr_copy_failed")).TextColor(c.Theme().Danger).Wrap()
		case qrpreview.Copied:
			ui.Text(c, text("tag_copied")).TextColor(c.Theme().TextMuted).Wrap()
		}
	}, func() {
		ui.Row(c).Gap(6).Wrap().Justify(ui.End).Children(func() {
			if kit.Button(c, uikit.ButtonOptions{Label: text("common_close"), Disabled: busy}).Clicked() {
				d.open = false
			}
			if kit.Button(c, uikit.ButtonOptions{
				Label: text("native_qr_copy_svg"), Primary: true, Disabled: !d.Controller.CanCopy() || busy,
			}).Clicked() {
				copy()
			}
		})
	})
	return d.open
}

func (d *QRDialog) Close() {
	d.Controller.Close()
	d.open, d.image = false, nil
}
