package native

import (
	"context"
	"encoding/base64"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/qrpreview"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/patterns"
	nativerecipes "github.com/qiyuanhuakai/deziro-ui/packages/ui-presets/recipes/native"
)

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
	form.Close()
	view.Frame()
	if form.image != nil || form.Open() || view.HasText("authorized summary") || form.Controller.State() != (qrpreview.Snapshot{}) {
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
