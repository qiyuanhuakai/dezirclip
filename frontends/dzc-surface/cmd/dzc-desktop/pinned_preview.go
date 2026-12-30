package main

import (
	"context"
	"crypto/sha256"
	"errors"
	"reflect"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/dezirclip/clients/go/client"
	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/controls"
)

// Only the selection and its authority cross the pipe. Each pinned native window
// reads its own body and follows the Service even after the main renderer exits.
type pinPreviewRequest struct {
	Params     protocol.DesktopEntryParams
	Appearance previewAppearance
	Bounds     mygo.Rectangle
}

type pinnedPreview struct {
	owner        *client.Client
	ticket       pinPreviewRequest
	window       *mygo.Window
	cancel       context.CancelFunc
	body         *previewBody
	loading      bool
	sized        bool
	imageView    controls.ImageViewport
	opacity      previewOpacityControl
	video        pinnedVideo
	presentation *pinnedPreviewView
	recipeDigest [sha256.Size]byte
}

// Accessed only on the native event thread.
var pinnedWindows = make(map[*pinnedPreview]struct{})

func (p *pinnedPreview) applyAppearance(resolved nativeSurfaceAppearance) (materialChanged, skinChanged bool) {
	a := &p.ticket.Appearance
	appearance := resolved.preview
	dark := appearance.Mode == "dark"
	materialChanged = !a.Frame.SameGeometry(resolved.frame) || a.Dark != dark
	old := a.Palette
	skinChanged = materialChanged || old == nil || !reflect.DeepEqual(old.Tokens, appearance.Tokens) ||
		p.recipeDigest != resolved.recipeDigest || a.custom != resolved.custom
	if appearance.Locale != "" && appearance.Locale != a.Language {
		a.localize(mainLanguage(appearance.Locale))
		skinChanged = true
		if p.window != nil && p.window.Title() != a.windowTitle(true) {
			p.window.SetTitle(a.windowTitle(true))
		}
	}
	a.Palette, a.Frame, a.Background, a.Dark = &appearance, resolved.frame, nil, dark
	a.viewer = resolved.viewer
	a.toolbarKit, p.recipeDigest, a.custom = resolved.pickerKit, resolved.recipeDigest, resolved.custom
	return materialChanged, skinChanged
}

func refreshPinnedAppearance(owner *client.Client, resolved nativeSurfaceAppearance) {
	for preview := range pinnedWindows {
		if preview.owner == owner && !preview.window.IsDestroyed() {
			materialChanged, skinChanged := preview.applyAppearance(resolved)
			if materialChanged {
				preview.ticket.Appearance.applyMaterial(preview.window)
			}
			preview.opacity.applyPreference(int(resolved.preview.Opacity*100 + .5))
			if skinChanged && preview.presentation != nil {
				preview.presentation.appearance.Notify()
			}
		}
	}
}

func openPinnedPreview(owner *client.Client, ticket *pinPreviewRequest, resolved nativeSurfaceAppearance, closed func()) error {
	// Session entries have negative IDs. The Host authorizes them against
	// this same service instance and epoch, just like the original flyout.
	if ticket == nil || ticket.Params.Id == 0 || ticket.Params.ServiceInstanceId != owner.Hello().State.ServiceInstanceId ||
		ticket.Bounds.Width <= 0 || ticket.Bounds.Height <= 0 {
		return errors.New("InvalidPreview")
	}
	p := &pinnedPreview{owner: owner, ticket: *ticket}
	if resolved.preview.Valid() {
		p.applyAppearance(resolved)
	}
	frame := ticket.Bounds
	area := mygo.Screen.DisplayMatching(frame).WorkArea
	if area.Width < 1 || area.Height < 1 {
		return errors.New("PreviewDisplayUnavailable")
	}
	width, height := min(frame.Width, area.Width), min(frame.Height, area.Height)
	p.opacity = previewOpacityControl{value: ticket.Appearance.Opacity, committed: ticket.Appearance.Opacity, epoch: ticket.Params.ExpectedEpoch, library: Library{owner}}
	p.window = mygo.NewWindow(mygo.WindowOptions{Title: p.ticket.Appearance.windowTitle(true), Width: width, Height: height, Hidden: true,
		Frameless: true, SkipTaskbar: true, Transparent: true, Content: ui.View(p.view)})
	p.opacity.window = p.window
	p.opacity.reload()
	pinnedWindows[p] = struct{}{}
	p.window.OnClosed(func() { delete(pinnedWindows, p); p.conceal(); closed() })
	p.window.OnBlur(func() {
		if p.ticket.Params.Reveal {
			p.conceal()
		}
	})
	p.ticket.Appearance.applyMaterial(p.window)
	p.window.SetAlwaysOnTop(true)
	p.window.SetPosition(max(area.X, min(frame.X, area.X+area.Width-width)), max(area.Y, min(frame.Y, area.Y+area.Height-height)))
	p.window.ShowInactive()
	if !ticket.Params.Reveal {
		p.refresh(false)
	}
	return nil
}

func (p *pinnedPreview) conceal() {
	p.video.close()
	if p.cancel != nil {
		p.cancel()
		p.cancel = nil
	}
	p.body = nil
	p.imageView = controls.ImageViewport{}
	p.loading = false
	p.syncView()
}

type pinnedPreviewView struct {
	appearance *ui.Signal[uint64]
	body       *ui.Signal[*previewBody]
	loading    *ui.Signal[bool]
	player     *ui.Signal[*ui.VideoPlayer]
	videoBusy  *ui.Signal[bool]
	videoError *ui.Signal[bool]
}

func (p *pinnedPreview) syncView() {
	if view := p.presentation; view != nil {
		view.body.Set(p.body)
		view.loading.Set(p.loading)
		view.player.Set(p.video.player)
		view.videoBusy.Set(p.video.request != nil)
		view.videoError.Set(p.video.failed)
	}
}

func (p *pinnedPreview) view() {
	c := ui.Current()
	if p.presentation == nil {
		p.presentation = &pinnedPreviewView{
			appearance: ui.NewSignal(uint64(0)), body: ui.NewSignal(p.body), loading: ui.NewSignal(p.loading),
			player: ui.NewSignal(p.video.player), videoBusy: ui.NewSignal(p.video.request != nil), videoError: ui.NewSignal(p.video.failed),
		}
	}
	view := p.presentation
	ui.Dynamic(func() {
		view.appearance.Get()
		a := p.ticket.Appearance
		a.windowPanel(c, &p.opacity).Children(func() {
			p.drawToolbar(c, a, view)
			ui.Dynamic(func() {
				body := view.body.Get()
				if body == nil {
					ui.Text(a.Concealed).Style(style.Wrap(true))
					a.controls().Button(c, controls.ButtonOptions{Label: a.Retry}).Disabled(view.loading).OnClick(func() { p.refresh(true) })
					return
				}
				body.metadata(a.Language)
				if p.drawVideo(c, a) {
					return
				}
				if bitmap := body.mediaBitmap(); bitmap != nil {
					ui.Box().Style(style.Width(style.Fill), style.Grow(1), style.MinHeight(0)).Children(func() {
						p.imageView.Draw(c, bitmap, a.ImageZoom)
					})
				} else {
					body.draw(c)
				}
			})
		})
	})
}

func (p *pinnedPreview) drawToolbar(c *ui.Context, a previewAppearance, view *pinnedPreviewView) {
	canZoom := ui.NewMemo(func() bool {
		body := view.body.Get()
		return body != nil && body.mediaBitmap() != nil && view.player.Get() == nil
	})
	ui.Dynamic(func() {
		options := a.toolbarOptions(true, controls.ViewerToolbarAction{
			Label: a.Close, Icon: "pin", Active: true, Run: func() { p.window.Update(p.window.Close) },
		})
		if canZoom.Get() {
			options.Zoom = p.imageView.Magnification(controls.ViewerZoomLabels{In: a.ZoomIn, Out: a.ZoomOut, Actual: a.Actual, Fit: a.Fit, FitLabel: a.FitLabel})
		}
		p.opacity.drawToolbar(c, a, options)
	})
}

func (p *pinnedPreview) refresh(retry bool) {
	p.conceal()
	ctx, cancel := context.WithCancel(context.Background())
	p.cancel = cancel
	p.loading = true
	p.syncView()
	go func() {
		defer func() {
			p.window.Update(func() {
				if ctx.Err() == nil {
					p.conceal()
				}
			})
		}()
		loadCtx, stop := context.WithTimeout(ctx, 6*time.Second)
		defer stop()
		host, err := p.owner.DesktopConnection(loadCtx)
		if err != nil {
			return
		}
		defer host.Close()
		params := p.ticket.Params
		var status protocol.ServiceStatus
		if host.Call(loadCtx, protocol.MethodServiceStatus, struct{}{}, "ServiceStatus", &status) != nil || status.Privacy.Active ||
			status.State.ServiceInstanceId != params.ServiceInstanceId {
			return
		}
		if retry {
			params.ExpectedEpoch = status.State.PrivacyEpoch
		}
		body, state, err := readPreview(loadCtx, host, params, true)
		if err != nil {
			return
		}
		stop()
		p.window.Update(func() {
			if ctx.Err() != nil {
				return
			}
			if params.Reveal && !p.window.IsFocused() {
				p.conceal()
				return
			}
			p.opacity.epoch = params.ExpectedEpoch
			p.body = body
			p.loading = false
			p.syncView()
			if !p.sized {
				p.sized = true
				if body.mediaBitmap() != nil {
					frame := p.window.Bounds()
					area := mygo.Screen.DisplayMatching(frame).WorkArea
					width, height := body.preferredSize(area)
					if width > 0 && height > 0 {
						p.window.SetBounds(mygo.Rectangle{X: max(area.X, min(frame.X, area.X+area.Width-width)),
							Y: max(area.Y, min(frame.Y, area.Y+area.Height-height)), Width: width, Height: height})
					}
				}
			}
		})
		wait := uint16(500)
		for ctx.Err() == nil {
			var result protocol.EventsResult
			poll, done := context.WithTimeout(ctx, 2*time.Second)
			err := host.Call(poll, protocol.MethodEventsSubscribe, protocol.SubscribeParams{AfterSequence: state.EventSequence, WaitMs: &wait}, "EventsResult", &result)
			done()
			if err != nil || result.ResyncRequired || result.State.ServiceInstanceId != params.ServiceInstanceId || result.State.PrivacyEpoch != params.ExpectedEpoch {
				return
			}
			changed := false
			for _, event := range result.Events {
				if event.Event == protocol.EventKindServiceStateChanged && event.Data.Status != nil && *event.Data.Status == "view_settings_changed" {
					changed = true
				}
				if event.Event == protocol.EventKindPrivacyStateChanged || event.Event == protocol.EventKindHistoryReset ||
					((event.Event == protocol.EventKindEntryDeleted || event.Event == protocol.EventKindEntryUpdated) &&
						(event.Data.EntryId == nil || *event.Data.EntryId == params.Id)) {
					return
				}
			}
			if changed {
				mygo.RunOnMain(func() {
					if ctx.Err() == nil && !p.window.IsDestroyed() {
						p.opacity.reload()
					}
				})
			}
			state = result.State
		}
	}()
}
