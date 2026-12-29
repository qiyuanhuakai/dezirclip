package quickpaste

import (
	"context"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/quickpaste"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/tagedit"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/internal/desktop/application"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/internal/desktop/native"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/controls"
)

func (p *Panel) drawRingPreview(m *ringMenu, r float32, dock string) {
	w, h, dy, dx := 1.46*r, 1.26*r, float32(0), float32(0)
	lines := 5
	switch dock {
	case "left", "right":
		w, h, dx, lines = .62*r, 1.04*r, .59*r, 3
		if dock == "right" {
			dx = -dx
		}
	case "top":
		w, h, dy, lines = 1.16*r, .58*r, .58*r, 1
	}
	box := ui.Column().Style(absolute(r+dx-w/2, r+dy-h/2, w, h), style.Align(style.Center), style.Justify(style.Center),
		style.Overflow(style.Clip), style.Gap(5)).PassThrough(true)
	box.Children(func() {
		ui.Dynamic(func() {
			rows, index := m.view.Get(), m.selected.Get()
			row, ok := rows.Row(m.model, index)
			if !ok {
				message := p.word("empty")
				if status := p.visual.status.Get(); status.loading {
					message = p.word("loading")
				} else if status.err != "" {
					message = status.err
				}
				ui.Text(message).Style(style.Width(w-2), style.TextAlign(style.Center), style.FontSize(12), style.MaxLines(3)).PassThrough(true)
				return
			}
			if row.Kind == "" {
				ui.Text(p.word("hidden")).Style(style.FontSize(12)).PassThrough(true)
				return
			}
			kind := ringCategory(row.Kind)
			label := p.word("kind_" + kind)
			if label == "" {
				label = kind
			}
			ui.Row().Style(style.Align(style.Center), style.Gap(4)).PassThrough(true).Children(func() {
				controls.MetadataIcon(kind)
				ui.Text(label).Style(style.FontSize(12), style.FontWeight(style.Bold)).PassThrough(true)
			})
			thumb := p.watchRingImage(rows, row)
			ui.Dynamic(func() {
				if bitmap := thumb.Get(); bitmap != nil {
					reserved := float32(59)
					if dock == "top" {
						reserved = 40
					}
					ui.Image(func() ui.ImageSource { return bitmap }).Fit(ui.Contain).Style(style.Width(w-4), style.Height(max(16, h-reserved))).PassThrough(true)
				} else if row.Text != "" && row.Text != "["+row.Kind+"]" {
					ui.Text(row.Text).Style(style.Width(w-2), style.TextAlign(style.Center), style.FontSize(14), style.MaxLines(lines)).PassThrough(true)
				}
			})
			if row.SourceApp != "" {
				ui.Text(row.SourceApp).Style(style.Width(w-2), style.TextAlign(style.Center), style.SingleLine(true), style.FontSize(11), style.TextColor(style.Palette.TextMuted)).PassThrough(true)
			}
			if row.Timestamp > 0 && dock != "top" {
				ui.Text(time.UnixMilli(row.Timestamp).Format("01/02 15:04")).Style(style.FontSize(10), style.TextColor(style.Palette.TextMuted)).PassThrough(true)
			}
		})
	})
}

func usableThumbnail(row quickpaste.ViewRow, entry protocol.DesktopEntry) bool {
	if row.Kind != "image" || entry.Id != row.ID || entry.Timestamp != row.Timestamp || entry.ContentType != "image" || entry.Tags == nil {
		return false
	}
	for _, tag := range entry.Tags {
		if tagedit.IsReserved(tag) {
			return false
		}
	}
	return true
}

// Only the native desktop can request a bounded thumbnail. The standalone
// surface keeps its metadata-only grant. Moving on cancels pending work.
func (p *Panel) watchRingImage(rows *quickpaste.View, row quickpaste.ViewRow) *ui.Signal[ui.ImageSource] {
	image := ui.NewSignal[ui.ImageSource](nil)
	if row.Kind != "image" || p.local == nil || p.local.owner == nil || p.window == nil || p.ringExpanded != nil || !p.model.CanSelect() {
		return image
	}
	window, state := p.window, p.model.State
	reader := application.NewLibraryReader(p.local.owner, nil)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	timer := time.AfterFunc(95*time.Millisecond, func() {
		size, omit := uint32(256), true
		entry, returned, err := reader.Entry(ctx, protocol.DesktopEntryParams{ServiceInstanceId: state.ServiceInstanceId, ExpectedEpoch: state.PrivacyEpoch, Id: row.ID, ThumbnailDimension: &size, OmitOcrText: &omit})
		if err != nil || ctx.Err() != nil || !quickpaste.SameIdentity(state, returned) || !usableThumbnail(row, entry) {
			return
		}
		bitmap := native.PreviewImage(entry.Content)
		if bitmap == nil || ctx.Err() != nil {
			return
		}
		window.Update(func() {
			if ctx.Err() != nil || p.window != window || p.ringExpanded != nil {
				return
			}
			if id, ok := rows.SelectedID(&p.model); ok && id == row.ID {
				image.Set(bitmap)
			}
		})
	})
	ui.OnCleanup(func() { timer.Stop(); cancel() })
	return image
}
