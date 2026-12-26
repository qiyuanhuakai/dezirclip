package main

import (
	"context"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/preview"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/internal/desktop/native"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/controls"
)

type nativeCardIcons struct {
	cache preview.Cache[nativeCardKey, ui.ImageSource]
	ready *ui.Signal[uint64]
}

// Only the leading slot watches completions. A row waiting for one of the
// bounded read slots retries while mounted, without rebuilding its actions.
func (n *nativeMain) cardSourceIcon(row protocol.DesktopEntry) func() {
	key, kind := n.iconKey(row), row.ContentType
	if n.cardIcons.ready == nil {
		n.cardIcons.ready = ui.NewSignal(uint64(0))
	}
	ready := n.cardIcons.ready
	return func() {
		ui.Box().Style(style.Width(24), style.Height(22), style.AlignSelf(style.Start),
			style.Align(style.Center), style.Justify(style.Center), style.Shrink(0)).PassThrough(true).Children(func() {
			ui.Dynamic(func() {
				icon, loaded := n.cardIcons.cache.Lookup(key)
				if !loaded && n.cardIcons.ready == ready && n.canLoadCardPreview(row) {
					ready.Get()
					n.loadCardIcon(key)
				}
				if icon != nil {
					ui.Image(func() ui.ImageSource { return icon }).Fit(ui.Contain).Style(style.Width(16), style.Height(16)).PassThrough(true)
				} else {
					controls.MetadataIcon(kind)
				}
			})
		})
	}
}

func (n *nativeMain) loadCardIcon(key nativeCardKey) {
	session, state, library := n.session, n.history.State(), n.library
	load := n.cardIcons.cache.Begin(session, key)
	if load == nil {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(load.Context(), 4*time.Second)
		defer cancel()
		source, err := library.SourceIcon(ctx, protocol.DesktopEntryParams{
			Id: key.id, ServiceInstanceId: state.ServiceInstanceId, ExpectedEpoch: state.PrivacyEpoch,
		})
		var icon ui.ImageSource
		if err == nil && source != nil && ctx.Err() == nil {
			icon = native.PreviewIcon(*source, int(key.dimension))
		}
		n.updateIfChanged(session, func() bool {
			n.cardIcons.complete(load, icon)
			return false
		})
	}()
}

func (icons *nativeCardIcons) complete(load *preview.Load[nativeCardKey], icon ui.ImageSource) {
	if icons.cache.CompleteSized(load, icon, imageCost(icon), iconPixelBudget) {
		icons.ready.Notify()
	}
}
