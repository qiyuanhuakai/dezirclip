package main

import (
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/controls"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/patterns"
	nativerecipes "github.com/qiyuanhuakai/deziro-ui/packages/ui-presets/recipes/native"
)

var picture = samplePicture(160, 96)

func samplePicture(width, height int) *ui.Bitmap {
	bitmap := image.NewRGBA(image.Rect(0, 0, width, height))
	for _, block := range []struct {
		area image.Rectangle
		tint color.RGBA
	}{
		{image.Rect(0, 0, 160, 96), color.RGBA{R: 33, G: 54, B: 90, A: 255}},
		{image.Rect(12, 12, 92, 77), color.RGBA{R: 100, G: 161, B: 177, A: 255}},
		{image.Rect(103, 24, 145, 56), color.RGBA{R: 220, G: 199, B: 138, A: 255}},
		{image.Rect(104, 66, 136, 71), color.RGBA{R: 230, G: 232, B: 240, A: 255}},
	} {
		area := image.Rect(block.area.Min.X*width/160, block.area.Min.Y*height/96,
			block.area.Max.X*width/160, block.area.Max.Y*height/96)
		draw.Draw(bitmap, area, image.NewUniform(block.tint), image.Point{}, draw.Src)
	}
	return ui.NewBitmap(bitmap)
}

func (g *gallery) previewToolbar(c *ui.Context) {
	opacity := ui.NewSignal(g.previewOpacity)
	pinned := ui.NewSignal(g.previewPinned)
	pin := func(value bool) {
		g.previewPinned = value
		pinned.Set(value)
	}
	viewer := controls.NewViewer(nativerecipes.Viewer(g.theme, g.mode), "")
	ui.Dynamic(func() {
		close := func() { pin(false) }
		bar := controls.ViewerToolbarOptions{
			Title: "Content preview", OpacityLabel: "Preview opacity", DragLabel: "Move preview",
			Movable: pinned.Get(), Opacity: opacity, OnOpacityChange: func(value float64) { g.previewOpacity = value },
		}
		if pinned.Get() {
			bar.Actions = []controls.ViewerToolbarAction{{Icon: "pin", Label: "Close preview", Active: true, Run: close}}
			bar.Zoom = g.previewImage.Magnification(controls.ViewerZoomLabels{In: "Zoom in", Out: "Zoom out", Actual: "Actual size", Fit: "Fit image", FitLabel: "Fit"})
		} else {
			bar.Actions = []controls.ViewerToolbarAction{{Icon: "pin", Label: "Pin preview", Run: func() { pin(true) }}, {Icon: "close", Label: "Close preview", Run: close}}
		}
		viewer.Toolbar(c, bar)
	})
}

func (g *gallery) imageViewport(c *ui.Context) {
	ui.Column().Style(style.Width(style.Percent(100)), style.Height(240), style.Gap(4)).Children(func() {
		ui.Text("Image preview").Style(style.FontSize(16))
		g.previewImage.Draw(c, picture, "Image preview")
	})
}

func (g *gallery) attachmentGallery(c *ui.Context) {
	files := []patterns.PreviewAttachment{
		{Name: "Project.png"}, {Name: "Screenshot.png"}, {Name: "Notes.pdf"}, {Name: "Planning.xlsx"},
		{Name: "Desktop.zip"}, {Name: "Summary.txt"}, {Name: "Log.txt"},
	}
	compact, expanded := strings.HasPrefix(g.state, "compact"), g.state == "expanded"
	if strings.Contains(g.state, "media") || expanded {
		for i := range files[:2] {
			files[i].Bitmap = picture
		}
	}
	width := float32(480)
	if strings.Contains(g.state, "narrow") {
		width = 220
	}
	ui.Column().Style(style.Width(width), style.Align(style.Stretch)).Children(func() {
		g.cards.ItemCard(c, patterns.ContentCardOptions{Summary: "Attachment card", Compact: compact, Width: width, Media: func(contentWidth float32) {
			g.cards.AttachmentGallery(c, files, patterns.AttachmentGalleryOptions{
				Label: "Attachments", Width: contentWidth, Compact: compact, Expanded: expanded,
			})
		}})
	})
}

var historyPictures = []struct {
	label  string
	bitmap *ui.Bitmap
}{{"Small image", samplePicture(32, 24)}, {"Landscape image", picture}, {"Portrait image", samplePicture(72, 230)}}

func inspectMediaCards(fixture string, tester *ui.Tester) any {
	cards := make(map[string]ui.Rect)
	switch fixture {
	case "attachment-preview":
		cards["Attachment card"], _ = tester.Find("Attachment card")
	case "history-rich-text":
		cards["Formatted clipboard card"], _ = tester.Find("Formatted clipboard card")
	default:
		for _, sample := range historyPictures {
			if bounds, ok := tester.Find(sample.label); ok {
				cards[sample.label] = bounds
			}
		}
	}
	return struct {
		Texts []string
		Cards map[string]ui.Rect
	}{tester.Texts(), cards}
}

func (g *gallery) historyImages(c *ui.Context) {
	compact := strings.HasPrefix(g.state, "compact")
	ui.Column().Style(style.Width(220), style.Gap(4), style.Align(style.Stretch)).Children(func() {
		for _, sample := range historyPictures {
			options := patterns.CardImageOptions{Label: sample.label, Source: sample.bitmap, Compact: compact}
			switch {
			case strings.HasSuffix(g.state, "missing"):
				options.Source, options.Missing = nil, "Image deleted"
			case strings.HasSuffix(g.state, "unavailable"):
				options.Source, options.Unavailable = nil, "Preview unavailable"
			case strings.HasSuffix(g.state, "pending"):
				options.Source = nil
			}
			g.cards.ItemCard(c, patterns.ContentCardOptions{
				Heading: "Editor", Detail: "12:30", Summary: sample.label, Width: 220, Compact: compact,
				Actions: g.cardCommands(c, false),
				Media: func(width float32) {
					options.Width = width
					g.cards.CardImage(c, options)
				},
			})
			if options.Source == nil {
				break
			}
		}
	})
}

func (g *gallery) historyOCR(c *ui.Context) {
	const width = 330
	compact := g.state == "compact-expanded"
	label, tone := "OCR text", patterns.ItemStatusPositive
	expanded := ui.NewSignal(g.ocrExpanded)
	result := &patterns.ItemCardTextDetailsOptions{Label: "OCR text", Selectable: true, TriggerLabel: "Toggle OCR text",
		Text: "Invoice 0842\nTotal: 86.40", Expanded: expanded.Get,
		OnToggle: func() {
			g.ocrExpanded = !g.ocrExpanded
			expanded.Set(g.ocrExpanded)
		}}
	if g.state == "processing" {
		label, tone = "Recognizing text…", patterns.ItemStatusPending
		result = nil
	}
	if g.state == "failed" {
		label, tone = "OCR failed", patterns.ItemStatusNegative
		result = nil
	}
	if g.state == "unsupported" {
		label, tone = "OCR unavailable", patterns.ItemStatusNeutral
		result = nil
	}
	var details func()
	if result != nil {
		details = func() { g.cards.ItemCardTextDetails(c, *result) }
	}
	ui.Column().Style(style.Width(width), style.Align(style.Stretch)).Children(func() {
		g.cards.ItemCard(c, patterns.ContentCardOptions{
			Heading: "Editor", Detail: "12:30", Summary: "Invoice image", Width: width, Compact: compact,
			MetaTrailing: func() { g.cards.ItemCardStatus(c, label, tone) }, Details: details,
			Actions: g.cardCommands(c, false),
			Media: func(contentWidth float32) {
				g.cards.CardImage(c, patterns.CardImageOptions{
					Width: contentWidth, Compact: compact, Source: picture, Label: "Invoice image",
				})
			},
		})
	})
}

func (g *gallery) inputRegion(c *ui.Context, wheel bool) {
	panel := ui.Column().Style(style.Width(320), style.Height(144), style.Padding(12), style.BorderWidth(1),
		style.BorderColor(style.Palette.Accent), style.Radius(8)).Label("Input target")
	panel.Children(func() {
		if wheel {
			wheelCount := ui.NewSignal(g.wheelCount)
			controls.WheelHotZone(c, func(ui.ScrollEvent) {
				g.wheelCount++
				wheelCount.Set(g.wheelCount)
			}, func() {
				ui.Text("Wheel input").Style(style.FontSize(16))
				ui.Text(func() string {
					if count := wheelCount.Get(); count != 0 {
						return fmt.Sprintf("%d scroll", count)
					}
					return "Scroll over this area"
				}).Style(style.FontSize(16))
			})
			return
		}
		selected := ui.NewSignal(string(g.resizeDirection))
		ui.Text("Resize preview").Style(style.FontSize(16))
		ui.Text(selected).Style(style.FontSize(16))
		controls.ResizeHandles(c, "Resize preview", func(direction controls.ResizeDirection) {
			g.resizeDirection = direction
			selected.Set(string(direction))
		})
	})
}
