package main

import (
	"image"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/richtext"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/internal/desktop/platform"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/internal/windowappearance"
)

func TestPreviewTooltipPaintsOpaqueTextOnTransparentRoot(t *testing.T) {
	for _, backgroundOpacity := range []int{0, 65, 100} {
		for _, dark := range []bool{false, true} {
			a := previewAppearance{Dark: dark, Opacity: backgroundOpacity, Pin: "固定此预览", Close: "关闭预览", OpacityLabel: "透明度"}
			opacity := previewOpacityControl{value: 65}
			view := ui.NewTester(func() {
				c := ui.Current()
				a.panel(c).Children(func() {
					opacity.drawToolbar(c, a, a.hoverToolbarOptions(false, nil, nil))
				})
			}, 360, 160)
			before := image.NewRGBA(view.Image().Bounds())
			copy(before.Pix, view.Image().Pix)
			rect, ok := view.Find(a.Pin)
			if !ok {
				t.Fatal("pin button missing")
			}
			view.MoveTo(ui.Point{X: rect.X + rect.W/2, Y: rect.Y + rect.H/2})
			view.Advance(700 * time.Millisecond)
			after := view.Image()
			textPixels := 0
			for y := 45; y < 120; y++ {
				for x := 0; x < 360; x++ {
					pixel := after.RGBAAt(x, y)
					if pixel == before.RGBAAt(x, y) || pixel.A < 250 {
						continue
					}
					if (!dark && pixel.R > 220 && pixel.G > 220 && pixel.B > 220) ||
						(dark && pixel.R < 60 && pixel.G < 60 && pixel.B < 60) {
						textPixels++
					}
				}
			}
			if directory := os.Getenv("DZC_VISUAL_DIR"); directory != "" {
				mode := "light"
				if dark {
					mode = "dark"
				}
				if err := os.MkdirAll(directory, 0700); err != nil {
					t.Fatal(err)
				}
				file, err := os.Create(filepath.Join(directory, "preview-toolbar-"+mode+"-"+strconv.Itoa(backgroundOpacity)+".png"))
				if err != nil {
					t.Fatal(err)
				}
				err = png.Encode(file, after)
				file.Close()
				if err != nil {
					t.Fatal(err)
				}
			}
			if textPixels < 5 {
				t.Fatalf("dark=%t opacity=%d: tooltip text is invisible (%d pixels), anchor=%+v, texts=%q", dark, backgroundOpacity, textPixels, rect, view.Texts())
			}
		}
	}
}

func TestPreviewVisualFixture(t *testing.T) {
	directory := os.Getenv("DZC_VISUAL_DIR")
	if directory == "" {
		t.Skip("visual export directory is not set")
	}
	if err := os.MkdirAll(directory, 0700); err != nil {
		t.Fatal(err)
	}
	for _, dark := range []bool{false, true} {
		mode := "light"
		if dark {
			mode = "dark"
		}
		p := &pinnedPreview{ticket: pinPreviewRequest{Appearance: previewAppearance{Title: "Content preview", Dark: dark, Opacity: 85, Close: "Close preview", OpacityLabel: "Opacity"}},
			opacity: previewOpacityControl{value: 85},
			body: &previewBody{source: "DezirClip", kind: "rich_text", timestamp: 1794222000000,
				formatted: previewDocument(richtext.ParseHTML("<h2>Native content preview</h2><p>Clipboard notes keep <b>bold text</b>, <i>emphasis</i> and paragraph spacing.</p><p>The compact toolbar shares the same visual hierarchy as the main WebView.</p><p>A second paragraph stays readable in both light and dark themes.</p>"))}}
		frame := ui.NewTester(p.view, 480, 320).Image()
		if frame.RGBAAt(0, 0).A != 0 {
			t.Fatal("preview corners must be transparent")
		}
		file, err := os.Create(filepath.Join(directory, "preview-"+mode+".png"))
		if err != nil {
			t.Fatal(err)
		}
		err = png.Encode(file, frame)
		file.Close()
		if err != nil {
			t.Fatal(err)
		}
	}
}

func TestLongPreviewOpensAtFirstParagraph(t *testing.T) {
	const opening = "First paragraph"
	for name, contents := range map[string]richtext.Text{
		"html":  richtext.ParseHTML("<p>" + opening + "</p>" + strings.Repeat("<p>Later paragraph</p>", 40)),
		"plain": richtext.NewText(opening + strings.Repeat("\nLater paragraph", 40)),
	} {
		t.Run(name, func(t *testing.T) {
			doc := previewDocument(contents)
			view := ui.NewTester(func() { drawRichPreview(ui.Current(), doc) }, 360, 160)
			view.ClickAt(ui.Point{X: 30, Y: 12})
			anchor, caret := doc.Selection()
			if anchor != caret || caret <= 0 || caret > len(opening) {
				t.Fatalf("hit near the top selected position %d:%d, outside the first paragraph", anchor, caret)
			}
		})
	}
}

func TestRichPreviewPaintsOnlyOneBackground(t *testing.T) {
	for _, dark := range []bool{false, true} {
		for _, opacity := range []int{0, 65, 100} {
			a := previewAppearance{Dark: dark, Opacity: opacity}
			a.Background = &struct{ R, G, B uint8 }{55, 89, 124}
			theme := a.theme()
			blank := ui.NewTester(func() { ui.Current().SetTheme(theme) }, 360, 160).Image().RGBAAt(230, 90)
			doc := previewDocument(richtext.ParseHTML("<p><b>Visible formatted text</b></p>"))
			frame := ui.NewTester(func() {
				c := ui.Current()
				c.SetTheme(theme)
				drawRichPreview(c, doc)
			}, 360, 160).Image()
			if got := frame.RGBAAt(230, 90); got != blank {
				t.Fatalf("dark=%v opacity=%d: editor background %v, root %v", dark, opacity, got, blank)
			}
			visible := false
			for y := 0; y < 60 && !visible; y++ {
				for x := 0; x < 220; x++ {
					pixel := frame.RGBAAt(x, y)
					if pixel.A >= 220 && pixel != blank {
						visible = true
						break
					}
				}
			}
			if !visible {
				t.Fatalf("dark=%v opacity=%d: formatted text missing", dark, opacity)
			}
		}
	}
}

func TestGlassPreviewClearsAndRestoresInPlace(t *testing.T) {
	a := previewAppearance{Frame: windowappearance.Builtin(windowappearance.LiquidGlass, "light")}
	control := &previewOpacityControl{value: 65}
	view := ui.NewTester(func() { a.windowPanel(ui.Current(), control) }, 360, 160)
	for _, pct := range []int{65, 0, 100, 0} {
		control.applyPreference(pct)
		view.Frame()
		got := view.Image().RGBAAt(180, 152).A
		if math.Abs(float64(got)-float64(pct)*2.55) > 1 {
			t.Fatalf("preview opacity %d%% painted alpha %d", pct, got)
		}
	}
}

func TestPreviewPanelKeepsBackgroundOpacityInsideBorder(t *testing.T) {
	for _, opacity := range []int{0, 40, 75, 100} {
		a := previewAppearance{Opacity: opacity}
		frame := ui.NewTester(func() {
			a.panel(ui.Current()).Children(func() { ui.Text("Visible preview content") })
		}, 360, 160).Image()
		if alpha := frame.RGBAAt(180, 152).A; math.Abs(float64(alpha)-float64(opacity)*2.55) > 1 {
			t.Fatalf("opacity %d: interior background alpha %d", opacity, alpha)
		}
		if frame.RGBAAt(0, 0).A != 0 {
			t.Fatal("rounded corner must be transparent")
		}
		t.Logf("opacity %d: corner-border alpha=%d, interior alpha=%d", opacity, frame.RGBAAt(356, 156).A, frame.RGBAAt(180, 152).A)
	}
}

func TestPreviewNeverCoversItsSourceRow(t *testing.T) {
	for _, c := range []struct {
		area, row mygo.Rectangle
		point     mygo.Point
		w, h      int
	}{
		{mygo.Rectangle{Width: 800, Height: 600}, mygo.Rectangle{X: 224, Y: 290, Width: 352, Height: 40}, mygo.Point{X: 430, Y: 130}, 480, 286},
		{mygo.Rectangle{X: -300, Width: 300, Height: 320}, mygo.Rectangle{X: -300, Y: 100, Width: 300, Height: 40}, mygo.Point{X: -290, Y: 90}, 300, 176},
		{mygo.Rectangle{Width: 200, Height: 150}, mygo.Rectangle{Width: 200, Height: 150}, mygo.Point{}, 0, 0},
	} {
		r := previewBounds(c.area, c.row, c.point)
		if r.Width != c.w || r.Height != c.h {
			t.Fatalf("unexpected fitted size: %+v", r)
		}
		if r.Width == 0 {
			continue
		}
		if r.X < c.area.X || r.Y < c.area.Y || r.X+r.Width > c.area.X+c.area.Width || r.Y+r.Height > c.area.Y+c.area.Height ||
			(r.X < c.row.X+c.row.Width && r.X+r.Width > c.row.X && r.Y < c.row.Y+c.row.Height && r.Y+r.Height > c.row.Y) {
			t.Fatalf("invalid preview area %+v for row %+v on %+v", r, c.row, c.area)
		}
	}
}

func TestMixedDPIPreviewUsesParentPhysicalWorkArea(t *testing.T) {
	for _, scenario := range []struct {
		parent, work mygo.Rectangle
		origin       mygo.Point
		dpi          int
	}{
		{mygo.Rectangle{X: 1500, Y: 800, Width: 352, Height: 380}, mygo.Rectangle{Width: 1920, Height: 1080}, mygo.Point{X: 1500, Y: 800}, 96},
		{mygo.Rectangle{X: 1470, Y: 320, Width: 352, Height: 380}, mygo.Rectangle{X: 1920, Width: 2560, Height: 1440}, mygo.Point{X: 1838, Y: 400}, 120},
	} {
		parent := scenario.parent
		area := platform.PreviewParentArea(parent, scenario.origin, scenario.work, float64(scenario.dpi)/96)
		row := mygo.Rectangle{X: parent.X, Y: parent.Y + 100, Width: 352, Height: 40}
		r := previewBounds(area, row, mygo.Point{X: 1864, Y: 740})
		px := func(dip int) int { return (dip*scenario.dpi + 48) / 96 } // MyGo Windows Flyout.Place conversion.
		x, y := scenario.origin.X+px(r.X-parent.X), scenario.origin.Y+px(r.Y-parent.Y)
		endX, endY := x+px(r.Width), y+px(r.Height)
		work := scenario.work
		if r.Width <= 0 || r.Height <= 0 || x < work.X || y < work.Y || endX > work.X+work.Width || endY > work.Y+work.Height ||
			(x < scenario.origin.X+px(row.Width) && endX > scenario.origin.X && y < scenario.origin.Y+px(140) && endY > scenario.origin.Y+px(100)) {
			t.Fatalf("native anchor could flip or obscure its source: (%d,%d)-(%d,%d), work=%+v", x, y, endX, endY, work)
		}
	}
}

func TestPinnedWindowRepaintsBackground(t *testing.T) {
	p := &pinnedPreview{ticket: pinPreviewRequest{Appearance: previewAppearance{Opacity: 40, Close: "Close", OpacityLabel: "Opacity"}}, opacity: previewOpacityControl{value: 40}, body: &previewBody{text: "content"}}
	view := ui.NewTester(p.view, 360, 240)
	before := view.Image().RGBAAt(350, 230)
	p.opacity.applyPreference(77)
	view.Frame()
	after := view.Image().RGBAAt(350, 230)
	if before.A != 102 || after.A != 196 {
		t.Fatalf("expected alpha to change from 102 to 196, got %v -> %v", before, after)
	}
}

func TestPinnedOpacityRefreshPreservesPendingSliderWrite(t *testing.T) {
	control := previewOpacityControl{value: 48, committed: 65, writing: true}
	control.applyPreference(20)
	if control.value != 48 || control.committed != 65 {
		t.Fatalf("saved preferences overwrote the pending slider: %+v", control)
	}
	control.writing = false
	control.applyPreference(0)
	if control.value != 0 || control.sliderValue().Peek() != 0 || control.committed != 0 || control.revision != 1 {
		t.Fatalf("a settled slider did not receive the updated preference: %+v", control)
	}
}

func TestPinnedPreviewSharesToolbarWithWorkingOpacityAndZoom(t *testing.T) {
	t.Setenv("XDG_SESSION_TYPE", "x11")
	t.Setenv("WAYLAND_DISPLAY", "")
	t.Setenv("WAYLAND_SOCKET", "")
	for _, id := range []string{"acrylic", "mica", "macos", "liquid-glass", "retro", "scifi"} {
		for _, mode := range []string{"light", "dark"} {
			for _, width := range []int{280, 320, 480} {
				t.Run(id+"/"+mode+"/"+strconv.Itoa(width), func(t *testing.T) {
					p := &pinnedPreview{
						ticket: pinPreviewRequest{Appearance: previewAppearance{
							Frame: windowappearance.Frame{Kind: id}, Dark: mode == "dark", Title: "Clipboard content preview", Close: "Close preview", OpacityLabel: "Preview opacity",
							ImageZoom: "Image zoom", ZoomOut: "Zoom out", ZoomIn: "Zoom in", Fit: "Fit image", FitLabel: "Fit", Actual: "Actual size",
						}},
						opacity: previewOpacityControl{value: 65},
						body:    &previewBody{bitmap: ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 260, 190)))},
					}
					view := ui.NewTester(p.view, float32(width), 250)
					for _, label := range []string{"Preview opacity", "Zoom out", "Zoom in", "Fit image", "Actual size", "Close preview"} {
						box, ok := view.Find(label)
						if !ok || box.X < 0 || box.X+box.W > float32(width) {
							t.Fatalf("%s is clipped in the toolbar at width %d: %+v", label, width, box)
						}
					}
					actual, _ := view.Find("Actual size")
					closeButton, _ := view.Find("Close preview")
					if actual.Y < closeButton.Y+closeButton.H && closeButton.Y < actual.Y+actual.H &&
						actual.X < closeButton.X+closeButton.W && closeButton.X < actual.X+actual.W {
						t.Fatalf("Actual size and Close preview overlap at width %d: %+v and %+v", width, actual, closeButton)
					}
					if err := view.Click("Actual size"); err != nil {
						t.Fatal(err)
					}
					if scale, fit := p.imageView.Zoom(); fit || scale != 1 {
						t.Fatalf("Actual size should render at 100%%, got %v and fit=%t", scale, fit)
					}
					slider, _ := view.Find("Preview opacity")
					view.ClickAt(ui.Point{X: slider.X + slider.W/3, Y: slider.Y + slider.H/2})
					if p.opacity.value < 20 || p.opacity.value > 45 {
						t.Fatalf("toolbar slider did not control preview opacity: %d", p.opacity.value)
					}
					alpha := view.Image().RGBAAt(20, 235).A
					if alpha != uint8(math.Round(float64(p.opacity.value*255)/100)) {
						t.Fatalf("preview background alpha is %d at %d%% opacity", alpha, p.opacity.value)
					}
					if scale, fit := p.imageView.Zoom(); fit || scale != 1 {
						t.Fatal("changing panel opacity replaced the image zoom state")
					}
					if err := view.Click("Fit image"); err != nil {
						t.Fatal(err)
					}
					if _, fit := p.imageView.Zoom(); !fit {
						t.Fatal("Fit image did not restore automatic sizing")
					}
				})
			}
		}
	}
}
