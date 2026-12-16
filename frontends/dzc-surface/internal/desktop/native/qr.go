package native

import (
	"context"
	"errors"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/qrpreview"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/controls"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/patterns"
)

// QRDialog adapts the QR controller to MyGo's presentation and image decoder.
type QRDialog struct {
	Controller                *qrpreview.Controller
	open                      *ui.Signal[bool]
	zoom                      *ui.Signal[bool]
	image                     ui.ImageSource
	previewButton, zoomButton ui.Element
	changed                   *ui.Signal[uint64]
}

func NewQRDialog(controller *qrpreview.Controller) *QRDialog {
	return &QRDialog{Controller: controller, open: ui.NewSignal(true), zoom: ui.NewSignal(false), changed: ui.NewSignal(uint64(0))}
}

func (d *QRDialog) Protected() bool { return d.Controller.Protected() }
func (d *QRDialog) Open() bool      { return d.open.Get() }
func (d *QRDialog) Publish()        { d.changed.Set(d.changed.Get() + 1) }

// ZoomGrid is observed by the window adapter only during explicit enlargement.
func (d *QRDialog) ZoomGrid() int {
	if grid, ok := d.image.(*ui.Bitmap); d.zoom.Get() && ok {
		side, _ := grid.Size()
		return side
	}
	return 0
}

// GridButtonBounds returns the laid-out control, which can lag behind a
// native window resize until the next frame.
func (d *QRDialog) GridButtonBounds() ui.Rect {
	if d.zoom.Peek() {
		return d.zoomButton.Bounds()
	}
	return d.previewButton.Bounds()
}

func qrPreviewImage(source string) ui.ImageSource {
	image := PreviewImage(source)
	if bitmap, ok := image.(*ui.Bitmap); ok {
		return bitmap.Pixelated()
	}
	return image
}

func qrPreviewSize(image ui.ImageSource, window ui.Size) float32 {
	space := max(48, min(window.Width-84, window.Height-188, 400))
	if bitmap, ok := image.(*ui.Bitmap); ok {
		side, _ := bitmap.Size()
		if side > 0 && side <= 185 {
			// A normal symbol including its quiet zone is at most 185 modules.
			// Let a dense grid grow with the window, keeping whole pixels where possible.
			limit := min(space, max(256, float32(side*4)))
			if limit >= float32(side) {
				return float32(int(limit) / side * side)
			}
			return limit
		}
	}
	return min(256, space)
}

// Fit whole cells to physical pixels, including the eight modules reserved
// for the quiet zone. A non-integer scale can erase entire timing marks.
func qrGridRect(image ui.ImageSource, bounds ui.Rect, scale float32) ui.Rect {
	grid, ok := image.(*ui.Bitmap)
	if !ok || scale <= 0 {
		return bounds
	}
	side, _ := grid.Size()
	pixels := int(min(bounds.W, bounds.H)*scale + 0.001)
	if side <= 0 || pixels < side {
		return bounds
	}
	size := float32(pixels/side*side) / scale
	return ui.Rect{X: bounds.X + (bounds.W-size)/2, Y: bounds.Y + (bounds.H-size)/2, W: size, H: size}
}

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
		image = qrPreviewImage(preview.Image)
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

func (d *QRDialog) View(c *ui.Context, kit *patterns.Dialogs, recipe *controls.Kit, text func(string, ...string) string, busy bool, copySVG func()) bool {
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
						return qrPreviewSize(d.image, c.Size().Get())
					}
					ui.Box().Style(style.Width(style.Fill), style.Height(size), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
						d.imageButton(title, text("preview_toolbar_zoom_in"), size, true)
					})
					ui.Text(state.Preview.Summary).Style(style.Width(style.Fill), style.SingleLine(true), style.TextColor(c.Theme().TextMuted))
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
				kit.DialogActions(c, patterns.ScrollableDialog, actions)
			} else {
				recipeDialogActions(c, *recipe, actions)
			}
		})
	}
	if recipe == nil {
		kit.DialogView(c, d.open, patterns.DialogViewOptions{Title: title, Busy: isBusy, Layout: patterns.ScrollableDialog}, body, footer)
	} else {
		recipeScrollableDialog(c, *recipe, d.open, controls.DialogOptions{Title: title, Busy: isBusy}, "", body, footer)
	}
	// Keep enlargement in this dialog's authorization and focus scope.
	// No separate preview window or second read of a protected entry.
	controls.DialogView(d.zoom, controls.DialogOptions{Title: title}, func(backdrop, panel ui.Element) {
		size := func() float32 {
			window := c.Size().Get()
			return min(window.Width, window.Height)
		}
		backdrop.Style(style.Background(style.RGBA(0, 0, 0, .65)))
		panel.Style(style.Width(size), style.Height(size))
		d.imageButton(title, text("preview_toolbar_zoom_out"), size, false)
	})
	return d.open.Get()
}

func (d *QRDialog) imageButton(title, label string, size func() float32, enlarge bool) {
	cursor := style.CursorZoomOut
	if enlarge {
		cursor = style.CursorZoomIn
	}
	button := ui.ButtonBase().Label(label).FocusRing(true).
		Style(style.Width(size), style.MaxWidth(style.Percent(100)), style.Height(size), style.Cursor(cursor)).
		OnClick(func() { d.zoom.Set(enlarge && d.image != nil && d.open.Peek()) })
	if enlarge {
		d.previewButton = button
	} else {
		d.zoomButton = button
	}
	button.Children(func() {
		ui.Box().Style(style.Width(style.Fill), style.Height(style.Fill), style.Background(style.Hex("#ffffff"))).
			Label(title).PassThrough(true).Draw(func(p *ui.Painter, bounds ui.Rect) {
			p.Image(d.image, qrGridRect(d.image, bounds, p.Scale()), ui.Contain)
		})
	})
}

func (d *QRDialog) Close() {
	d.Controller.Close()
	d.zoom.Set(false)
	d.open.Set(false)
	d.previewButton, d.zoomButton = ui.Element{}, ui.Element{}
	d.image = nil
}
