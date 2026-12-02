package native

import (
	"context"
	"encoding/base64"
	"testing"
	"time"

	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/qrpreview"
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
	select {
	case apply := <-posted:
		apply()
	case <-time.After(3 * time.Second):
		t.Fatal("QR preview did not post its result")
	}
	if form.image == nil || !form.Controller.CanCopy() {
		t.Fatal("QR result did not decode and become copyable")
	}
	form.Close()
	if form.image != nil || form.open || form.Controller.State() != (qrpreview.Snapshot{}) {
		t.Fatal("closing the adapter retained the image or controller result")
	}
}
