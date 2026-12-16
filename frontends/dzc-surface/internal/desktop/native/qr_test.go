package native

import (
	"bytes"
	"context"
	"encoding/base64"
	"image"
	"image/png"
	"testing"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/qrpreview"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/patterns"
	nativerecipes "github.com/qiyuanhuakai/deziro-ui/packages/ui-presets/recipes/native"
)

func TestQRPreviewPixelEdgesSurviveRedraw(t *testing.T) {
	// The Host sends a grayscale PNG. Exercise a black module surrounded
	// by white and force MyGo to re-upload the preview from its backing data.
	src := image.NewGray(image.Rect(0, 0, 29, 29))
	for i := range src.Pix {
		src.Pix[i] = 255
	}
	src.Pix[4*src.Stride+4] = 0
	var data bytes.Buffer
	if err := png.Encode(&data, src); err != nil {
		t.Fatal(err)
	}
	preview := "data:image/png;base64," + base64.StdEncoding.EncodeToString(data.Bytes())
	bitmap, ok := qrPreviewImage(preview).(*ui.Bitmap)
	if !ok {
		t.Fatal("could not load the grayscale preview")
	}
	bitmap.ReleasePixels()
	view := ui.NewTester(func() {
		ui.Image(bitmap).Fit(ui.Contain).Style(style.Width(145), style.Height(145))
	}, 145, 145)
	frame := view.Image()
	for y := 18; y < 27; y++ {
		for x := 18; x < 27; x++ {
			want := uint8(255)
			if x >= 20 && x < 25 && y >= 20 && y < 25 {
				want = 0
			}
			if pixel := frame.RGBAAt(x, y); pixel.R != want || pixel.G != want || pixel.B != want || pixel.A != 255 {
				t.Fatalf("preview pixel at %d, %d: got %v, want gray %d", x, y, pixel, want)
			}
		}
	}
}

func TestQRGridFitsDialogAcrossWindowSizes(t *testing.T) {
	for _, side := range []int{29, 33, 77, 177, 185} {
		grid := ui.NewBitmap(image.NewGray(image.Rect(0, 0, side, side)))
		for _, window := range []ui.Size{{Width: 250, Height: 300}, {Width: 352, Height: 380}, {Width: 860, Height: 940}} {
			size := qrPreviewSize(grid, window)
			if size > 400 || size > window.Width-84 || size > window.Height-188 || size <= 0 {
				t.Fatalf("grid %d in %+v clips at %v", side, window, size)
			}
			if window.Width >= 352 && (int(size) < side || int(size)%side != 0) {
				t.Fatalf("grid %d in %+v has partial modules at %v", side, window, size)
			}
		}
	}
}

func TestQRZoomClickAfterWindowResize(t *testing.T) {
	form := NewQRDialog(qrpreview.New(t.Context(), protocol.DesktopEntryParams{Id: 13, ServiceInstanceId: "host"}))
	defer form.Close()
	form.image = ui.NewBitmap(image.NewGray(image.Rect(0, 0, 185, 185))).Pixelated()
	grid := -1
	view := ui.NewTester(func() {
		c := ui.Current()
		ui.Watch(form.ZoomGrid, func(v, _ int) { c.Post(func() { grid = v }) })
		dialogs := patterns.NewDialogs(nativerecipes.Dialog("macos", "light"), nativerecipes.ScrollDialog("macos", "light"), "", nil)
		form.View(c, dialogs, nil, func(key string, _ ...string) string { return key }, false, func() {})
	}, 250, 300)
	view.Frame()
	view.ClickAt(form.GridButtonBounds().Center())
	view.Frame()
	if grid != 185 {
		t.Fatalf("enlargement did not report the new grid: %d", grid)
	}
	view.Resize(555, 555)
	view.Frame()
	bounds := form.GridButtonBounds()
	if bounds.W != 555 || bounds.H != 555 {
		t.Fatalf("zoom button did not fit the enlarged window: %+v", bounds)
	}
	view.ClickAt(bounds.Center())
	view.Frame()
	if grid != 0 || form.ZoomGrid() != 0 || !form.Open() {
		t.Fatalf("clicking the enlarged image must return to the original preview: %d", grid)
	}
}

func TestQRDialogClearsItsDecodedImage(t *testing.T) {
	params := protocol.DesktopEntryParams{Id: -7, ServiceInstanceId: "host", ExpectedEpoch: 4, Reveal: true}
	const svg = "<svg xmlns=\"http://www.w3.org/2000/svg\" width=\"8\" height=\"8\"><rect width=\"8\" height=\"8\"/></svg>"
	form := NewQRDialog(qrpreview.New(t.Context(), params))
	defer form.Close()
	posted := make(chan func(), 1)
	form.Load(func(_ context.Context, request protocol.DesktopEntryParams) (protocol.DesktopQrPreview, error) {
		if request != params {
			t.Errorf("unexpected entry request: %+v", request)
		}
		return protocol.DesktopQrPreview{
			Image:   "data:image/svg+xml;base64," + base64.StdEncoding.EncodeToString([]byte(svg)),
			Summary: "authorized summary", ContentSha256: "loaded digest",
		}, nil
	}, func(apply func()) { posted <- apply })
	view := ui.NewTester(func() {
		context := ui.Current()
		dialogs := patterns.NewDialogs(nativerecipes.Dialog("mica", "light"), nativerecipes.ScrollDialog("mica", "light"), "", nil)
		form.View(context, dialogs, nil, func(key string, _ ...string) string { return key }, false, func() {})
	}, 420, 360)
	if !view.HasText("common_loading") {
		t.Fatal("QR dialog did not render its pending result")
	}
	select {
	case apply := <-posted:
		apply()
	case <-time.After(3 * time.Second):
		t.Fatal("QR preview did not post its result")
	}
	view.Frame()
	if form.image == nil || !form.Controller.CanCopy() || !view.HasText("authorized summary") || view.HasText("common_loading") {
		t.Fatal("QR result did not become visible and copyable")
	}
	if err := view.Click("preview_toolbar_zoom_in"); err != nil || !form.zoom.Peek() {
		t.Fatalf("enlarge preview: %v", err)
	}
	view.Frame()
	view.Key(0, ui.KeyEscape)
	view.Frame()
	if form.zoom.Peek() || !form.Open() || !form.Controller.CanCopy() {
		t.Fatal("Escape should return to the same preview")
	}
	if err := view.Click("preview_toolbar_zoom_in"); err != nil {
		t.Fatal(err)
	}
	form.Close()
	view.Frame()
	if form.image != nil || form.Open() || form.zoom.Peek() || view.HasText("authorized summary") || form.Controller.State() != (qrpreview.Snapshot{}) {
		t.Fatal("closing the adapter retained the image or controller result")
	}
}

func TestQRDialogCloseRemainsClickableAfterStaleCopyInCompactWindow(t *testing.T) {
	const width, height = 300, 280
	const svg = "<svg xmlns=\"http://www.w3.org/2000/svg\" width=\"8\" height=\"8\"><rect width=\"8\" height=\"8\"/></svg>"
	const message = "Could not copy this QR code. Reopen the preview and try again."
	form := NewQRDialog(qrpreview.New(t.Context(), protocol.DesktopEntryParams{Id: 17, ServiceInstanceId: "host"}))
	defer form.Close()
	posted := make(chan func(), 1)
	await := func() {
		t.Helper()
		select {
		case apply := <-posted:
			apply()
		case <-time.After(3 * time.Second):
			t.Fatal("QR operation did not post its result")
		}
	}
	form.Load(func(context.Context, protocol.DesktopEntryParams) (protocol.DesktopQrPreview, error) {
		return protocol.DesktopQrPreview{
			Image:   "data:image/svg+xml;base64," + base64.StdEncoding.EncodeToString([]byte(svg)),
			Summary: "Clipboard entry preview\nwith two lines", ContentSha256: "previous-digest",
		}, nil
	}, func(apply func()) { posted <- apply })
	text := func(key string, _ ...string) string {
		switch key {
		case "native_qr_code":
			return "QR code"
		case "native_qr_copy_svg":
			return "Copy SVG"
		case "native_qr_copy_failed":
			return message
		case "common_close":
			return "Close"
		}
		return key
	}
	view := ui.NewTester(func() {
		c := ui.Current()
		dialogs := patterns.NewDialogs(nativerecipes.Dialog("mica", "light"), nativerecipes.ScrollDialog("mica", "light"), "", nil)
		form.View(c, dialogs, nil, text, false, func() {
			if !form.Controller.Copy(func(context.Context, protocol.DesktopQrCopyParams) error {
				return qrpreview.ErrChanged
			}, func(apply func()) {
				posted <- func() { apply(); form.Publish() }
			}) {
				t.Error("the loaded QR preview did not request a copy")
			}
		})
	}, width, height)
	await()
	view.Frame()
	copyButton, found := view.Find("Copy SVG")
	if !found || copyButton.Center().Y >= height {
		t.Fatalf("copy is unavailable before feedback: %+v", copyButton)
	}
	view.ClickAt(copyButton.Center())
	await()
	view.Frame()
	if form.Controller.State().Feedback != qrpreview.Changed || form.Controller.CanCopy() || !view.HasText(message) {
		t.Fatal("stale copy should show an error and disable subsequent copies")
	}
	closeButton, found := view.Find("Close")
	if !found || closeButton.X < 0 || closeButton.Y < 0 || closeButton.X+closeButton.W > width || closeButton.Y+closeButton.H > height {
		t.Fatalf("stale copy feedback moved the Close button outside the viewport: %+v", closeButton)
	}
	view.ClickAt(closeButton.Center())
	if form.Open() {
		t.Fatal("clicking Close did not dismiss the dialog")
	}
}
