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

type foregroundTestHost struct {
	testWindowTargetHost
	target          protocol.WindowsPasteTarget
	xid             *uint32
	paste           protocol.DesktopCopyParams
	lookups, pastes int
	afterLookup     func()
}

func (h *foregroundTestHost) Call(ctx context.Context, method protocol.Method, params any, schema string, dst any) error {
	switch method {
	case protocol.MethodDesktopPasteTarget:
		h.lookups++
		if h.xid != nil {
			dst.(*protocol.QueueTarget).X11 = h.xid
		} else {
			dst.(*protocol.QueueTarget).Windows = &h.target
		}
		if h.afterLookup != nil {
			h.afterLookup()
		}
		return nil
	case protocol.MethodDesktopWindowPaste:
		h.pastes++
		h.paste = params.(protocol.DesktopCopyParams)
		dst.(*protocol.OperationResult).Performed = true
		return nil
	default:
		return h.testWindowTargetHost.Call(ctx, method, params, schema, dst)
	}
}

func TestPassiveX11SelectionRequiresSameInputWindowThroughCapture(t *testing.T) {
	for _, scenario := range []struct {
		name     string
		reported uint32
		change   bool
		want     int
	}{
		{"same input", 20, false, 1},
		{"different child window", 21, false, 0},
		{"focus changed during capture", 20, true, 0},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			current := uintptr(20)
			host := &foregroundTestHost{xid: &scenario.reported}
			host.beforeCapture = func() {
				if scenario.change {
					current++
				}
			}
			target := &WindowTarget{open: func(context.Context) (windowTargetConnection, error) { return host, nil }}
			paste := target.ForegroundSelection(current, func() uintptr { return current })
			params := protocol.DesktopCopyParams{Id: 7, ServiceInstanceId: "synthetic", ExpectedEpoch: 4, Paste: true}
			err := paste(t.Context(), params)
			if (err == nil) != (scenario.want == 1) || host.selection != scenario.want || !host.closed {
				t.Fatalf("selection=%d, closed=%v, error=%v", host.selection, host.closed, err)
			}
			if !errors.Is(paste(t.Context(), params), errForegroundChanged) || host.selection != scenario.want {
				t.Fatal("a consumed pointer release was reused")
			}
		})
	}
}

func TestForegroundSelectionUsesCurrentBWithoutRestoringStaleA(t *testing.T) {
	const editorB = 20
	for _, scenario := range []struct {
		name          string
		reported      string
		change        bool
		invalidate    bool
		wantDelivered bool
	}{
		{name: "only current B is passed to the Host", reported: "20", wantDelivered: true},
		{name: "Host reported a different editor", reported: "30"},
		{name: "foreground changed after lookup", reported: "20", change: true},
		{name: "event authority invalidated during lookup", reported: "20", invalidate: true},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			previous := &testWindowTargetHost{}
			current := &foregroundTestHost{target: protocol.WindowsPasteTarget{
				Hwnd: scenario.reported, RootHwnd: scenario.reported, Pid: 200, ThreadId: 201, CreationTime100ns: "99",
			}}
			connections := []windowTargetConnection{previous, current}
			target := &WindowTarget{open: func(context.Context) (windowTargetConnection, error) {
				if len(connections) == 0 {
					return nil, errors.New("must not retry with another Host connection")
				}
				conn := connections[0]
				connections = connections[1:]
				return conn, nil
			}}
			t.Cleanup(target.Close)
			if err := target.Capture(t.Context()); err != nil {
				t.Fatal(err)
			}
			foreground := uintptr(editorB)
			current.afterLookup = func() {
				if scenario.change {
					foreground = 30
				}
				if scenario.invalidate {
					target.Invalidate()
				}
			}
			params := protocol.DesktopCopyParams{Id: 7, ServiceInstanceId: "synthetic", ExpectedEpoch: 4, Paste: true}
			send := target.ForegroundSelection(editorB, func() uintptr { return foreground })
			err := send(t.Context(), params)
			if scenario.wantDelivered {
				if err != nil || current.pastes != 1 || current.paste.ExpectedPasteTarget != &current.target ||
					current.paste.Id != params.Id || current.paste.ExpectedEpoch != params.ExpectedEpoch {
					t.Fatalf("current paste did not preserve the exact target and selection: %+v, error=%v", current.paste, err)
				}
			} else if !errors.Is(err, errForegroundChanged) || current.pastes != 0 {
				t.Fatalf("changed target dispatched a paste: count=%d error=%v", current.pastes, err)
			}
			if !previous.closed || previous.selection != 0 || current.selection != 0 || current.lookups != 1 || !current.closed {
				t.Fatalf("foreground route reused the old handoff: previous=%+v current=%+v", previous, current)
			}
			if err := send(t.Context(), params); !errors.Is(err, errForegroundChanged) {
				t.Fatalf("gesture could be reused: %v", err)
			}
		})
	}
}

func TestPassivePressNeverUsesAnotherEditorsTarget(t *testing.T) {
	previous, current := &testWindowTargetHost{}, &testWindowTargetHost{}
	host := previous
	target := &WindowTarget{open: func(ctx context.Context) (windowTargetConnection, error) {
		if host == current {
			if _, ok := ctx.Deadline(); !ok {
				t.Fatal("UI press requires a bounded capture")
			}
		}
		return host, nil
	}}
	if err := target.Capture(t.Context()); err != nil {
		t.Fatal(err)
	}
	// A keepalive or an earlier dispatch has the lock when another editor is clicked.
	target.mu.Lock()
	target.CapturePress(t.Context())
	target.mu.Unlock()
	if claimed, err := target.PasteEmoji(t.Context(), protocol.WindowEmojiParams{}); claimed || err != nil || previous.emoji != 0 {
		t.Fatalf("busy capture retained old editor: %v %v", claimed, err)
	}
	host = current
	target.CapturePress(t.Context())
	if claimed, err := target.PasteEmoji(t.Context(), protocol.WindowEmojiParams{}); !claimed || err != nil || current.emoji != 1 || !previous.closed {
		t.Fatalf("press did not use the new editor: %v %v", claimed, err)
	}
	expired, cancel := context.WithCancel(t.Context())
	cancel()
	target.CapturePress(expired)
	if !target.NeedsCapture() {
		t.Fatal("expired press published a destination")
	}
}
