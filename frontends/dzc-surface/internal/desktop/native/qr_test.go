package native

import (
	"context"
	"encoding/base64"
	"testing"
	"time"

	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
)

func TestQRDialogKeepsEntryAuthorizationAndDropsClosedResults(t *testing.T) {
	params := protocol.DesktopEntryParams{Id: -7, ServiceInstanceId: "host", ExpectedEpoch: 4, Reveal: true}
	const svg = `<svg xmlns="http://www.w3.org/2000/svg" width="8" height="8"><rect width="8" height="8"/></svg>`
	preview := protocol.DesktopQrPreview{
		Image:   "data:image/svg+xml;base64," + base64.StdEncoding.EncodeToString([]byte(svg)),
		Summary: "authorized summary", ContentSha256: "loaded digest",
	}
	post := make(chan func(), 1)
	dispatch := func(apply func()) { post <- apply }
	nextResult := func() func() {
		t.Helper()
		select {
		case apply := <-post:
			return apply
		case <-time.After(time.Second):
			t.Fatal("worker did not post a result")
			return nil
		}
	}
	load := func(form *QRDialog) {
		form.Load(func(_ context.Context, request protocol.DesktopEntryParams) (protocol.DesktopQrPreview, error) {
			if request != params {
				t.Errorf("preview requested a different entry: %+v", request)
			}
			return preview, nil
		}, dispatch)
	}
	form := NewQRDialog(t.Context(), params)
	defer form.Close()
	load(form)
	nextResult()()
	if !form.Ready() || !form.Protected() {
		t.Fatal("the authorized preview did not become ready")
	}
	form.Copy(func(_ context.Context, request protocol.DesktopQrCopyParams) error {
		expected := protocol.DesktopQrCopyParams{
			Id: params.Id, ServiceInstanceId: params.ServiceInstanceId, ExpectedEpoch: params.ExpectedEpoch,
			Reveal: params.Reveal, ContentSha256: preview.ContentSha256,
		}
		if request != expected {
			t.Errorf("copy was not bound to the displayed entry: %+v", request)
		}
		return nil
	}, dispatch)
	nextResult()()
	if form.message != "tag_copied" {
		t.Fatal("copy acknowledgement did not reach the dialog")
	}

	closed := NewQRDialog(t.Context(), params)
	defer closed.Close()
	load(closed)
	late := nextResult()
	closed.Close()
	late()
	if closed.Ready() || closed.summary != "" || closed.request.ContentSha256 != "" {
		t.Fatal("a late worker restored protected content after close")
	}
}
