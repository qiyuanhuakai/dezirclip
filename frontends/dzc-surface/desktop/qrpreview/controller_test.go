package qrpreview

import (
	"context"
	"testing"
	"time"

	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
)

func waitQR[T any](t *testing.T, results <-chan T) T {
	t.Helper()
	select {
	case operation := <-results:
		return operation
	case <-time.After(3 * time.Second):
		t.Fatal("QR request did not post its result")
		var zero T
		return zero
	}
}

func TestQRControllerBindsCopyAndRequiresReopenAfterChange(t *testing.T) {
	entry := protocol.DesktopEntryParams{Id: -7, ServiceInstanceId: "host", ExpectedEpoch: 4, Reveal: true}
	qr := New(t.Context(), entry)
	defer qr.Close()
	loaded := make(chan func() bool, 1)
	qr.Load(func(_ context.Context, request protocol.DesktopEntryParams) (protocol.DesktopQrPreview, error) {
		if request != entry {
			t.Errorf("preview rebound the entry: %+v", request)
		}
		return protocol.DesktopQrPreview{Image: "image", Summary: "authorized summary", ContentSha256: "original-digest"}, nil
	}, func(apply func() bool) { loaded <- apply })
	if !waitQR(t, loaded)() || !qr.CanCopy() || !qr.Protected() {
		t.Fatal("authorized preview did not load")
	}
	copied := make(chan func(), 1)
	write := func(_ context.Context, request protocol.DesktopQrCopyParams) error {
		expected := protocol.DesktopQrCopyParams{
			Id: entry.Id, ServiceInstanceId: entry.ServiceInstanceId, ExpectedEpoch: entry.ExpectedEpoch,
			Reveal: true, ContentSha256: "original-digest",
		}
		if request != expected {
			t.Errorf("copy rebound the preview: %+v", request)
		}
		return ErrChanged
	}
	post := func(apply func()) { copied <- apply }
	if !qr.Copy(write, post) || qr.Copy(write, post) {
		t.Fatal("copy did not reserve its operation")
	}
	waitQR(t, copied)()
	if qr.State().Feedback != Changed || qr.Copy(write, post) {
		t.Fatal("changed content remained copyable from an outdated preview")
	}
}

func TestQRControllerDropsPreviewAfterClose(t *testing.T) {
	qr := New(t.Context(), protocol.DesktopEntryParams{Id: 3, ServiceInstanceId: "host"})
	posted := make(chan func() bool, 1)
	qr.Load(func(context.Context, protocol.DesktopEntryParams) (protocol.DesktopQrPreview, error) {
		return protocol.DesktopQrPreview{Image: "protected image", Summary: "summary", ContentSha256: "digest"}, nil
	}, func(apply func() bool) { posted <- apply })
	apply := waitQR(t, posted)
	qr.Close()
	if apply() || qr.CanCopy() || qr.State() != (Snapshot{}) {
		t.Fatal("a late preview was restored after close")
	}
}
