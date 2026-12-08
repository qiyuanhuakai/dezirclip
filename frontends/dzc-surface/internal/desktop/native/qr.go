package native

import (
	"context"
	"errors"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/qrpreview"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/controls"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/uikit"
)

// QRDialog adapts the QR controller to MyGo's presentation and image decoder.
type QRDialog struct {
	Controller *qrpreview.Controller
	open       *ui.Signal[bool]
	image      ui.ImageSource
	changed    *ui.Signal[uint64]
}

func NewQRDialog(controller *qrpreview.Controller) *QRDialog {
	return &QRDialog{Controller: controller, open: ui.NewSignal(true), changed: ui.NewSignal(uint64(0))}
}

func (d *QRDialog) Protected() bool { return d.Controller.Protected() }
func (d *QRDialog) Open() bool      { return d.open.Get() }
func (d *QRDialog) Publish()        { d.changed.Set(d.changed.Get() + 1) }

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
			d.Publish()
		})
	})
	d.Publish()
}

func (d *QRDialog) View(c *ui.Context, kit uikit.Kit, recipe *controls.Kit, text func(string, ...string) string, busy bool, copySVG func()) bool {
	isBusy := func() bool {
		d.changed.Get()
		return busy || d.Controller.State().Copying
	}
	title := text("native_qr_code")
	body := func() {
		ui.Column().Style(style.Width(style.Fill), style.Gap(12)).Children(func() {
			ui.DynamicOn(d.changed.Get, func(_ uint64) {
				state := d.Controller.State()
				if state.Loading {
					ui.Text(text("common_loading"))
				}
				if d.image != nil {
					size := func() float32 {
						window := c.Size().Get()
						return max(48, min(256, window.Width-72, window.Height-175))
					}
					ui.Box().Style(style.Width(style.Fill), style.Height(size), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
						ui.Image(func() ui.ImageSource { return d.image }).Fit(ui.Contain).Style(style.Width(size), style.Height(size)).Label(title)
					})
					ui.Text(state.Preview.Summary).Style(style.TextColor(c.Theme().TextMuted))
				}
			})
		})
	}
	footer := func() {
		ui.Column().Style(style.Width(style.Fill), style.Shrink(0)).Children(func() {
			ui.DynamicOn(func() qrpreview.Feedback {
				d.changed.Get()
				return d.Controller.State().Feedback
			}, func(feedback qrpreview.Feedback) {
				switch feedback {
				case qrpreview.Unavailable:
					ui.Text(text("native_qr_unavailable")).Style(style.Wrap(true), style.TextColor(c.Theme().Danger))
				case qrpreview.CopyFailed, qrpreview.Changed:
					ui.Text(text("native_qr_copy_failed")).Style(style.Wrap(true), style.TextColor(c.Theme().Danger))
				case qrpreview.Copied:
					ui.Text(text("tag_copied")).Style(style.Wrap(true), style.TextColor(c.Theme().TextMuted))
				}
			})
			actions := controls.DialogActionsOptions{
				CancelLabel: text("common_close"), ConfirmLabel: text("native_qr_copy_svg"),
				Busy: isBusy,
				ConfirmDisabled: func() bool {
					d.changed.Get()
					return !d.Controller.CanCopy()
				},
				OnCancel: func() {
					if !isBusy() {
						d.open.Set(false)
					}
				},
				OnConfirm: func() {
					if d.Controller.CanCopy() && !isBusy() {
						copySVG()
					}
				},
			}
			if recipe == nil {
				kit.DialogActions(c, uikit.ScrollableDialog, actions)
			} else {
				recipeDialogActions(c, *recipe, actions)
			}
		})
	}
	if recipe == nil {
		kit.DialogView(c, d.open, uikit.DialogViewOptions{Title: title, Busy: isBusy, Layout: uikit.ScrollableDialog}, body, footer)
	} else {
		recipe.Scope(c).Children(func() {
			recipe.DialogWithOptions(c, d.open, controls.DialogOptions{Title: title, Busy: isBusy}, func() {
				ui.Column().Style(style.Width(style.Fill), style.Gap(8), style.MaxHeight(func() float32 {
					return max(0, c.Size().Get().Height-80)
				})).Children(func() {
					ui.ScrollView().Style(style.Width(style.Fill), style.MinHeight(0), style.Shrink(1)).Children(body)
					footer()
				})
			})
		})
	}
	return d.open.Get()
}

func (d *QRDialog) Close() {
	d.Controller.Close()
	d.open.Set(false)
	d.image = nil
}
