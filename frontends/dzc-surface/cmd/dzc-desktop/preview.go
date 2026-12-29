package main

import (
	"bytes"
	"context"
	"errors"
	"image"
	"log"
	"strings"
	"time"

	"github.com/MoeForge/moego/base64"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/richtext"
	"github.com/qiyuanhuakai/dezirclip/clients/go/client"
	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/preview"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/internal/desktop/platform"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/internal/windowappearance"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/controls"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/patterns"
	surfaceTheme "github.com/qiyuanhuakai/deziro-ui/packages/ui-native/theme"
	nativerecipes "github.com/qiyuanhuakai/deziro-ui/packages/ui-presets/recipes/native"
)

func parsePreviewAttachments(markup, names string) []patterns.PreviewAttachment {
	return preview.ParseAttachments(markup, names, func(name string, thumbnail []byte) patterns.PreviewAttachment {
		row := patterns.PreviewAttachment{Name: name}
		if len(thumbnail) != 0 {
			// Keep the rendered pixels without retaining the parser's buffer.
			row.Bitmap, _ = ui.DecodeBitmapScaled(thumbnail, 0)
		}
		return row
	})
}

// Preview adapts a privacy-bound presentation to a native flyout.
type Preview struct {
	owner        *client.Client
	resident     *residentBridge
	main, window *mygo.Window
	flyout       preview.Flyout
	opacity      *previewOpacityControl
}

type previewPlacement struct {
	Point  mygo.Point
	Source mygo.Rectangle
}

// Keep the flyout outside the triggering row, including when its full size cannot fit beside the main window.
func previewBounds(area, source mygo.Rectangle, preferred mygo.Point) mygo.Rectangle {
	return previewSizedBounds(area, source, preferred, 480, 320)
}

func previewSizedBounds(area, source mygo.Rectangle, preferred mygo.Point, desiredWidth, desiredHeight int) mygo.Rectangle {
	width, height := min(desiredWidth, area.Width), min(desiredHeight, area.Height)
	if width <= 0 || height <= 0 {
		return mygo.Rectangle{}
	}
	x1, y1 := area.X, area.Y
	x2, y2 := x1+area.Width, y1+area.Height
	const gap = 4
	// Each available strip excludes the entire source row on one axis.
	strips := [][4]int{
		{x1, y1, min(x2, source.X-gap), y2}, {max(x1, source.X+source.Width+gap), y1, x2, y2},
		{x1, y1, x2, min(y2, source.Y-gap)}, {x1, max(y1, source.Y+source.Height+gap), x2, y2},
	}
	var best mygo.Rectangle
	var bestBeside bool
	var distance int64
	for side, s := range strips {
		w, h := min(width, s[2]-s[0]), min(height, s[3]-s[1])
		if w <= 0 || h <= 0 {
			continue
		}
		x := max(s[0], min(source.X+(source.Width-w)/2, s[2]-w))
		y := max(s[1], min(preferred.Y, s[3]-h))
		switch side {
		case 0: // Left: keep the adjoining edges close.
			x = s[2] - w
		case 1:
			x = s[0]
		case 2:
			y = s[3] - h
		case 3:
			y = s[1]
		}
		dx, dy := int64(x-preferred.X), int64(y-preferred.Y)
		d := dx*dx + dy*dy
		beside := side < 2
		sameArea := w*h == best.Width*best.Height
		betterAlignment := beside && !bestBeside || beside == bestBeside && d < distance
		if w*h > best.Width*best.Height || sameArea && betterAlignment {
			best = mygo.Rectangle{X: x, Y: y, Width: w, Height: h}
			bestBeside, distance = beside, d
		}
	}
	return best
}

type previewLayout struct {
	Main     mygo.Rectangle
	WorkArea mygo.Rectangle
	Width    int
	Height   int
}

func (*Preview) Layout(ctx context.Context) (previewLayout, error) {
	main := mygo.CallerWindow(ctx)
	if main == nil {
		return previewLayout{}, errors.New("WindowUnavailable")
	}
	bounds := main.ContentBounds()
	area, _ := previewDisplay(main, bounds)
	if bounds.Width < 1 || bounds.Height < 1 || area.Width < 1 || area.Height < 1 {
		return previewLayout{}, errors.New("PreviewPositionUnavailable")
	}
	return previewLayout{bounds, area, min(480, area.Width), min(320, area.Height)}, nil
}

func (p *Preview) pinRequest(appearance previewAppearance) (pinPreviewRequest, bool) {
	params, ok := p.flyout.Entry()
	if !ok || p.window == nil || !p.window.IsVisible() {
		return pinPreviewRequest{}, false
	}
	bounds := p.window.Bounds()
	return pinPreviewRequest{Params: params, Appearance: appearance, Bounds: bounds}, bounds.Width > 0 && bounds.Height > 0
}

func (p *Preview) clear() {
	p.flyout.Clear()
	p.destroyWindow()
}

func (p *Preview) destroyWindow() {
	p.opacity = nil
	if p.window != nil {
		p.window.Destroy()
		p.window = nil
	}
}

type previewAppearance struct {
	Language string
	windowappearance.Frame
	Palette                                                         *surfaceTheme.Appearance
	Title, Pin, Close, Drag, Retry, Concealed, Failed, OpacityLabel string
	ZoomIn, ZoomOut, Fit, FitLabel, Actual, ImageZoom               string
	Opacity                                                         int
	Dark                                                            bool
	Background                                                      *struct{ R, G, B uint8 }
	toolbarKit                                                      *controls.Kit
	viewer                                                          *surfaceTheme.ViewerAppearance
	custom                                                          bool
}

func (a previewAppearance) theme() *ui.Theme {
	theme := ui.LightTheme()
	if a.Dark {
		theme = ui.DarkTheme()
	}
	if a.Palette != nil && a.Palette.Valid() {
		surfaceTheme.Apply(theme, a.Palette.Tokens)
	}
	if rgb := a.Background; rgb != nil {
		theme.Background = style.RGB(rgb.R, rgb.G, rgb.B)
	}
	theme.Background = theme.Background.Alpha(float32(max(0, min(100, a.Opacity))) / 100)
	return theme
}

func (p *Preview) Select(ctx context.Context, sequence uint64, id int64, state protocol.RuntimeState) {
	p.selectEntry(ctx, sequence, id, state, false, nil, previewAppearance{Opacity: 65})
}

func (a previewAppearance) applyMaterial(window *mygo.Window) {
	mode := "light"
	if a.Dark {
		mode = "dark"
	}
	if err := windowappearance.Apply(window, a.Frame.WithGlassOpacity(a.Opacity), mode, false); err != nil {
		log.Printf("preview material: %v", err)
	}
}

func (a previewAppearance) panel(c *ui.Context, liveOpacity ...func() int) ui.Element {
	opacity := func() int { return a.Opacity }
	if len(liveOpacity) != 0 {
		opacity = liveOpacity[0]
	}
	return a.Frame.Panel(a.renderPanel(c, opacity, nil), nil, a.viewerMode(), opacity)
}

func (a previewAppearance) windowPanel(c *ui.Context, control *previewOpacityControl) ui.Element {
	a.Frame.Observe(c, control.window, a.viewerMode(), "preview", control.displayed, nil)
	if !windowappearance.SystemGlass(a.Frame.Kind) {
		panel := a.Frame.Panel(a.renderPanel(c, control.displayed, nil), control.window, a.viewerMode(), control.displayed)
		// renderPanel sets the context theme. Subscribing its parent to
		// that signal would remount the toolbar on every recipe change.
		radius := ui.Untrack(c.Theme).Radius
		if a.Frame.CanvasCorners() {
			radius = a.Frame.Radius
		} else if a.panelFrame().Square {
			radius = 0
		}
		windowappearance.BindPanelCorners(control.window, panel, radius)
		return panel
	}
	return a.renderPanel(c, control.displayed, func(background style.Color, percent int) {
		windowappearance.TintGlass(control.window, background, percent)
	})
}

func (a previewAppearance) panelFrame() surfaceTheme.FloatingPanelAppearance {
	if a.viewer != nil {
		return a.viewer.Frame
	}
	if a.Frame.Kind != "" && a.Frame.Kind != windowappearance.Blur {
		return nativerecipes.FloatingPanel(a.Frame.Kind, a.viewerMode())
	}
	return surfaceTheme.FloatingPanelAppearance{}
}

func (a previewAppearance) renderPanel(c *ui.Context, opacity func() int, tint func(style.Color, int)) ui.Element {
	decorate := a
	decorate.Opacity = 100
	theme := decorate.theme()
	background := theme.Background
	// Tooltip defaults otherwise inherit the transparent root as their text color.
	theme.Inverse, theme.InverseText = theme.Text, background
	theme.Inverse.A, theme.InverseText.A = 255, 255
	theme.Background = style.Transparent
	c.SetTheme(theme)
	// Reading opacity while constructing the panel subscribes its parent to
	// every move. A remounted toolbar loses the slider's pointer capture.
	if tint != nil {
		ui.Effect(func() { tint(background, opacity()) })
	}
	frame := a.panelFrame()
	waylandTint := platform.NativeWayland() && !a.custom
	return controls.FloatingPanelShade(c, frame, func() style.Color {
		if prefs := c.Preferences(); prefs.ReduceTransparency || prefs.HighContrast {
			return background.Alpha(1)
		}
		if tint != nil {
			return style.Transparent
		}
		if waylandTint {
			return background.Alpha(waylandMaterialAlpha(a.Frame.Kind, opacity()))
		}
		return background.Alpha(float32(max(0, min(100, opacity()))) / 100)
	}, 10, 6)
}

func (a previewAppearance) controls() controls.Kit {
	if a.toolbarKit != nil {
		return *a.toolbarKit
	}
	if a.Palette != nil && a.Palette.Valid() {
		return controls.NewKit(a.Palette.Tokens, a.Dark)
	}
	return controls.Kit{}
}

func (a previewAppearance) viewerMode() string {
	if a.Dark {
		return "dark"
	}
	return "light"
}

func (a previewAppearance) viewerAppearance() surfaceTheme.ViewerAppearance {
	if a.viewer != nil {
		return *a.viewer
	}
	return nativerecipes.Viewer(a.Frame.Kind, a.viewerMode())
}

func (a previewAppearance) toolbarOptions(pinned bool, actions ...controls.ViewerToolbarAction) controls.ViewerToolbarOptions {
	title := a.Title
	if title == "" {
		title = "DezirClip"
	}
	return controls.ViewerToolbarOptions{
		Title: title, DragLabel: a.Drag, OpacityLabel: a.OpacityLabel, Movable: pinned, Actions: actions,
	}
}

func (a previewAppearance) hoverToolbarOptions(pending bool, onPin, onClose func()) controls.ViewerToolbarOptions {
	return a.toolbarOptions(false,
		controls.ViewerToolbarAction{Label: a.Pin, Icon: "pin", Disabled: pending, Run: onPin},
		controls.ViewerToolbarAction{Label: a.Close, Icon: "close", Run: onClose},
	)
}

func (p *Preview) ShowEntry(ctx context.Context, sequence uint64, id int64, instance string, epoch uint64, reveal bool, placement previewPlacement, appearance previewAppearance) {
	appearance.Frame = windowappearance.Builtin(appearance.Kind, appearance.viewerMode())
	p.selectEntry(ctx, sequence, id, protocol.RuntimeState{ServiceInstanceId: instance, PrivacyEpoch: epoch}, reveal, &placement, appearance)
}

func (p *Preview) Hide(ctx context.Context, sequence uint64) {
	p.selectEntry(ctx, sequence, 0, protocol.RuntimeState{}, false, nil, previewAppearance{Opacity: 65})
}

func (p *Preview) selectEntry(ctx context.Context, sequence uint64, id int64, state protocol.RuntimeState, reveal bool, placement *previewPlacement, appearance previewAppearance) {
	main := mygo.CallerWindow(ctx)
	if main == nil {
		return
	}
	main.Update(func() {
		p.present(main, sequence, id, state, reveal, placement, appearance)
	})
}

// present is also used by the native main window. The caller is on the UI thread.
func (p *Preview) present(main *mygo.Window, sequence uint64, id int64, state protocol.RuntimeState, reveal bool, placement *previewPlacement, appearance previewAppearance) {
	if main != p.main {
		return
	}
	params := protocol.DesktopEntryParams{Id: id, ServiceInstanceId: state.ServiceInstanceId, ExpectedEpoch: state.PrivacyEpoch, Reveal: reveal}
	visible := id != 0 && main.IsVisible() && !main.IsMinimized() && (!reveal || main.IsFocused())
	request, accepted := p.flyout.Replace(sequence, params, visible)
	if accepted {
		p.destroyWindow()
	}
	if request != nil {
		go p.load(main, request, placement, appearance)
	}
}

type previewBody struct {
	source, text   string
	bitmap         *ui.Bitmap
	sourceIcon     ui.ImageSource
	sourceIconView *ui.Signal[ui.ImageSource]
	formatted      *richtext.Document
	attachments    []patterns.PreviewAttachment
	kind           string
	timestamp      int64
}

func readPreview(ctx context.Context, host preview.SnapshotHost, params protocol.DesktopEntryParams, full bool) (*previewBody, protocol.RuntimeState, error) {
	row, state, err := preview.ReadContent(ctx, host, params, full)
	if err != nil {
		return nil, state, err
	}
	var bitmap *ui.Bitmap
	var formatted *richtext.Document
	var attachments []patterns.PreviewAttachment
	text := row.Content
	if row.ContentType == "image" {
		header, encoded, ok := strings.Cut(text, ",")
		if !ok || !strings.HasPrefix(header, "data:image/") || !strings.HasSuffix(header, ";base64") {
			return nil, state, client.ErrProtocol
		}
		raw, err := base64.StdEncoding.DecodeString(encoded)
		if err != nil {
			return nil, state, client.ErrProtocol
		}
		config, _, err := image.DecodeConfig(bytes.NewReader(raw))
		if err != nil || config.Height <= 0 || config.Width <= 0 || config.Width > 64*1024*1024/config.Height {
			clear(raw)
			return nil, state, client.ErrProtocol
		}
		if err := ctx.Err(); err != nil {
			clear(raw)
			return nil, state, err
		}
		bitmap, err = ui.DecodeBitmap(raw)
		clear(raw)
		if err != nil {
			return nil, state, client.ErrProtocol
		}
		text = ""
	} else if row.ContentType == "file" || row.ContentType == "files" || row.ContentType == "video" {
		markup := ""
		if row.HtmlContent != nil {
			markup = *row.HtmlContent
		}
		attachments = parsePreviewAttachments(markup, row.Preview)
	} else if row.ContentType == "rich_text" && row.HtmlContent != nil && len(*row.HtmlContent) <= 2*1024*1024 {
		formatted = previewDocument(richtext.ParseHTML(*row.HtmlContent))
	} else {
		if text == "" {
			text = row.Preview
		}
		// Bound shaping and layout work for long clipboard entries.
		if !full {
			for index := range text {
				if index >= 4096 {
					text = strings.Clone(text[:index]) + "…"
					break
				}
			}
		}
	}
	if bitmap == nil && formatted == nil && len(attachments) == 0 {
		formatted = previewDocument(richtext.NewText(text))
	}
	if err := ctx.Err(); err != nil {
		return nil, state, err
	}
	var sourceIcon ui.ImageSource
	if full && row.SourceApp != "" {
		sourceIcon = previewSourceImage(preview.ReadSourceIcon(ctx, host, params))
	}
	if err := preview.VerifyCurrent(ctx, host, state, full); err != nil {
		return nil, state, err
	}
	return &previewBody{attachments: attachments, sourceIcon: sourceIcon, source: row.SourceApp, text: text, bitmap: bitmap, formatted: formatted, kind: row.ContentType, timestamp: row.Timestamp}, state, nil
}

func (body *previewBody) metadata(language string) {
	ui.Row().Style(style.Width(style.Fill), style.Gap(5)).Children(func() {
		meta := style.Of(style.SingleLine(true), style.FontSize(11), style.TextColor(style.Palette.TextMuted))
		controls.MetadataIcon(body.kind)
		ui.Text(body.kind).Style(meta)
		if body.source != "" {
			icon := body.iconValue()
			ui.Show(func() bool { return icon.Get() != nil }, func() {
				ui.Image(icon).Fit(ui.Contain).Style(style.Width(14), style.Height(14))
			}, func() {
				controls.MetadataIcon("application")
			})
			ui.Text(body.source).Style(meta, style.Grow(1))
		}
		if body.timestamp > 0 {
			controls.MetadataIcon("clock")
			ui.Text(concisePreviewTime(body.timestamp, time.Now(), language)).Style(meta)
		}
	})
}

func (body *previewBody) iconValue() *ui.Signal[ui.ImageSource] {
	if body.sourceIconView == nil {
		body.sourceIconView = ui.NewSignalFunc(body.sourceIcon, nil)
	}
	return body.sourceIconView
}

func (body *previewBody) draw(c *ui.Context) {
	if bitmap := body.mediaBitmap(); bitmap != nil {
		ui.Image(bitmap).Fit(ui.Contain).Style(style.Width(style.Fill), style.Height(style.Fill))
	} else if len(body.attachments) > 0 {
		patterns.AttachmentPreview(c, body.attachments)
	} else if body.formatted != nil {
		drawRichPreview(c, body.formatted)
	} else {
		controls.TextViewport(c, body.text)
	}
}

func (p *Preview) ReloadOpacity(ctx context.Context) {
	main := mygo.CallerWindow(ctx)
	mygo.RunOnMain(func() {
		if main != nil && main == p.main && p.opacity != nil {
			p.opacity.reload()
		}
	})
}

func (p *Preview) PointerInside(ctx context.Context, sequence uint64) bool {
	main := mygo.CallerWindow(ctx)
	inside := false
	mygo.RunOnMain(func() {
		if p.main != main || p.flyout.Sequence() != sequence || p.window == nil {
			return
		}
		inside = previewPointerInside(p.window)
	})
	return inside
}

func (p *Preview) IsAlwaysOnTop(ctx context.Context) bool {
	main := mygo.CallerWindow(ctx)
	onTop := false
	mygo.RunOnMain(func() {
		if main != nil && p.main == main && p.window != nil && !p.window.IsDestroyed() {
			onTop = p.window.IsVisible() && p.window.IsAlwaysOnTop()
		}
	})
	return onTop
}

func (p *Preview) load(main *mygo.Window, request *preview.Presentation, placement *previewPlacement, appearance previewAppearance) {
	ctx, cancel := context.WithTimeout(request.Context(), 5*time.Second)
	defer cancel()
	params := request.Params()
	bodyReady := false
	defer func() {
		if !bodyReady && request.Context().Err() == nil {
			main.Update(func() {
				if p.main == main && p.flyout.Current(request) {
					p.clear()
				}
			})
		}
	}()
	host, err := p.owner.DesktopConnection(ctx)
	if err != nil {
		return
	}
	defer host.Close()
	body, _, err := readPreview(ctx, host, params, false)
	if err != nil {
		return
	}
	bodyReady = true
	main.Update(func() {
		if main != p.main || !p.flyout.Current(request) {
			return
		}
		if !main.IsVisible() || main.IsMinimized() || (params.Reveal && !main.IsFocused()) {
			p.clear()
			return
		}
		bounds := main.ContentBounds()
		area, cursor := previewDisplay(main, bounds)
		var preferred mygo.Point
		var source mygo.Rectangle
		if placement == nil {
			source = mygo.Rectangle{X: cursor.X, Y: cursor.Y, Width: 1, Height: 1}
			preferred = mygo.Point{X: cursor.X + 16, Y: cursor.Y}
		} else {
			preferred = mygo.Point{X: bounds.X + placement.Point.X, Y: bounds.Y + placement.Point.Y}
			source = placement.Source
			source.X += bounds.X
			source.Y += bounds.Y
		}
		// Fit the content before mapping the flyout, so its controls do not move under the pointer.
		theme := appearance.theme()
		width, height := body.hoverSize(area, theme)
		frame := previewSizedBounds(area, source, preferred, width, height)
		if frame.Width > 0 && frame.Width < width && body.formatted != nil {
			_, height = body.textSize(theme, frame.Width, min(area.Height, 560))
			frame = previewSizedBounds(area, source, preferred, frame.Width, height)
		}
		if frame.Width == 0 {
			p.clear()
			return
		}
		anchor := mygo.Rectangle{X: frame.X - bounds.X, Y: frame.Y - bounds.Y}
		side := mygo.PlacementBottomStart
		if platform.NativeWayland() && bounds.Width >= 3 && bounds.Height > 0 {
			// Give the compositor the card edges so it can flip the flyout.
			left := max(1, min(source.X-bounds.X, bounds.Width-2))
			right := max(left+1, min(source.X-bounds.X+source.Width, bounds.Width-1))
			top := max(0, min(source.Y-bounds.Y, bounds.Height-1))
			bottom := max(top+1, min(source.Y-bounds.Y+source.Height, bounds.Height))
			anchor = mygo.Rectangle{X: left, Y: top, Width: right - left, Height: bottom - top}
			side = mygo.PlacementRightStart
		}
		opacity := &previewOpacityControl{value: appearance.Opacity, committed: appearance.Opacity, epoch: params.ExpectedEpoch, library: Library{p.owner}}
		pinning, failed := ui.NewSignal(false), ui.NewSignal(false)
		p.window = mygo.NewFlyout(mygo.FlyoutOptions{Parent: main, Anchor: anchor, Placement: side, Width: frame.Width, Height: frame.Height, Hidden: true, Content: ui.View(func() {
			c := ui.Current()
			appearance.windowPanel(c, opacity).Children(func() {
				closePreview := func() {
					if !pinning.Peek() {
						main.Update(func() {
							if p.flyout.Current(request) {
								p.clear()
							}
						})
					}
				}
				pinPreview := func() {
					if pinning.Peek() || !p.flyout.Current(request) || p.window == nil {
						return
					}
					pinning.Set(true)
					failed.Set(false)
					pinAppearance := appearance
					pinAppearance.Opacity = opacity.value
					ticket, ok := p.pinRequest(pinAppearance)
					if !ok {
						pinning.Set(false)
						failed.Set(true)
						return
					}
					go func() {
						err := p.resident.send(context.Background(), residentRequest{Operation: "pin-preview", Preview: &ticket}, 10*time.Second)
						main.Update(func() {
							if p.flyout.Current(request) && p.window != nil {
								if err == nil {
									p.clear()
								} else {
									pinning.Set(false)
									failed.Set(true)
								}
							}
						})
					}()
				}
				options := appearance.hoverToolbarOptions(false, pinPreview, closePreview)
				options.Actions[0].DisabledWhen = pinning.Get
				opacity.drawToolbar(c, appearance, options)
				body.metadata(appearance.Language)
				ui.Show(failed, func() { ui.Text(appearance.Failed).Style(style.Wrap(true)) })
				body.draw(c)
			})
		})})
		opacity.window = p.window
		p.opacity = opacity
		opacity.reload()
		appearance.applyMaterial(p.window)
		if windowappearance.SystemGlass(appearance.Frame.Kind) {
			windowappearance.TintGlass(p.window, appearance.theme().Background, appearance.Opacity)
		}
		p.window.SetTitle(appearance.windowTitle(false))
		p.window.ShowInactive()
	})
	// Draw the preview with its generic metadata icon while the original app's icon loads.
	if body.source != "" {
		icon := previewSourceImage(preview.ReadSourceIcon(ctx, host, params))
		if icon != nil && ctx.Err() == nil {
			main.Update(func() {
				if p.main == main && p.flyout.Current(request) && p.window != nil && !p.window.IsDestroyed() {
					body.sourceIcon = icon
					body.iconValue().Set(icon)
				}
			})
		}
	}
}

func previewDocument(contents richtext.Text) *richtext.Document {
	doc := richtext.NewDocument(contents)
	doc.SetSelection(0, 0)
	return doc
}

func drawRichPreview(_ *ui.Context, document *richtext.Document) {
	richtext.EditorBase(document, richtext.EditorOptions{
		ReadOnly: true, Label: "富文本预览", OnLink: func(string) {},
	}).Style(style.Width(style.Fill), style.Height(style.Fill))
}
