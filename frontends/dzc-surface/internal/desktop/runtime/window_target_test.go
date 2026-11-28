package runtime

import (
	"context"
	"errors"
	"io"
	"testing"

	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
)

type testWindowTargetHost struct {
	beforeCapture func()
	healthError   error
	pasteError    error
	selection     int
	emoji         int
	closed        bool
}

func (h *testWindowTargetHost) Call(ctx context.Context, method protocol.Method, params any, schema string, dst any) error {
	switch method {
	case protocol.MethodDesktopWindowTarget:
		if h.beforeCapture != nil {
			h.beforeCapture()
		}
		dst.(*protocol.OperationResult).Performed = true
		return nil
	case protocol.MethodHealth:
		return h.healthError
	default:
		return errors.New("unexpected window target request")
	}
}

func (h *testWindowTargetHost) PasteWindowSelection(context.Context, protocol.DesktopCopyParams) error {
	h.selection++
	return h.pasteError
}

func (h *testWindowTargetHost) PasteWindowEmoji(context.Context, protocol.WindowEmojiParams) error {
	h.emoji++
	return h.pasteError
}

func (h *testWindowTargetHost) Close() error {
	h.closed = true
	return nil
}

func TestWindowTargetCannotPublishCaptureAcrossEventInvalidation(t *testing.T) {
	host := &testWindowTargetHost{}
	target := &WindowTarget{open: func(context.Context) (windowTargetConnection, error) { return host, nil }}
	// Pause the in-flight capture after the request went out. An event
	// reconnect in this window must win over the eventual Host reply.
	started, release := make(chan struct{}), make(chan struct{})
	host.beforeCapture = func() { close(started); <-release }
	done := make(chan error, 1)
	go func() { done <- target.Capture(t.Context()) }()
	<-started
	target.Invalidate()
	close(release)
	if err := <-done; err != nil || !target.NeedsCapture() || !host.closed {
		t.Fatalf("invalidated target survived capture: error=%v closed=%v", err, host.closed)
	}
	if claimed, err := target.PasteSelection(t.Context(), protocol.DesktopCopyParams{}); claimed || err != nil || host.selection != 0 {
		t.Fatalf("invalidated capture dispatched paste: claimed=%v error=%v", claimed, err)
	}
}

func TestWindowTargetDoesNotRetryAfterDispatchFailure(t *testing.T) {
	failed := &testWindowTargetHost{pasteError: io.ErrUnexpectedEOF}
	stale := &testWindowTargetHost{healthError: io.EOF}
	fresh := &testWindowTargetHost{}
	connections := []*testWindowTargetHost{failed, stale, fresh}
	target := &WindowTarget{open: func(context.Context) (windowTargetConnection, error) {
		host := connections[0]
		connections = connections[1:]
		return host, nil
	}}
	t.Cleanup(target.Close)

	if err := target.Capture(t.Context()); err != nil || target.NeedsCapture() {
		t.Fatalf("could not capture initial target: %v", err)
	}
	if claimed, err := target.PasteSelection(t.Context(), protocol.DesktopCopyParams{}); !claimed || !errors.Is(err, io.ErrUnexpectedEOF) || failed.selection != 1 || !failed.closed {
		t.Fatalf("failed dispatch must consume the target: claimed=%v error=%v", claimed, err)
	}
	if claimed, err := target.PasteEmoji(t.Context(), protocol.WindowEmojiParams{}); claimed || err != nil || failed.emoji != 0 {
		t.Fatalf("second action reused the target: claimed=%v error=%v", claimed, err)
	}

	if err := target.Capture(t.Context()); err != nil {
		t.Fatal(err)
	}
	target.KeepAlive(t.Context())
	if !stale.closed || !target.NeedsCapture() {
		t.Fatal("failed keepalive did not clear target")
	}
	if err := target.Capture(t.Context()); err != nil {
		t.Fatal(err)
	}
	if claimed, err := target.PasteEmoji(t.Context(), protocol.WindowEmojiParams{}); !claimed || err != nil || fresh.emoji != 1 || !fresh.closed {
		t.Fatalf("recaptured target failed: claimed=%v error=%v", claimed, err)
	}
}
