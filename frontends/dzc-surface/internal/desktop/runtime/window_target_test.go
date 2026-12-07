package runtime

import (
	"context"
	"errors"
	"io"
	"testing"

	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
)

type testWindowTargetHost struct {
	beforeCapture      func()
	expectedForeground *string
	captureError       error
	healthError        error
	pasteError         error
	selection          int
	emoji              int
	closed             bool
}

func (h *testWindowTargetHost) Call(ctx context.Context, method protocol.Method, params any, schema string, dst any) error {
	switch method {
	case protocol.MethodDesktopWindowTarget:
		h.expectedForeground = params.(protocol.WindowTargetParams).ExpectedForegroundBeforeActivation
		if h.beforeCapture != nil {
			h.beforeCapture()
		}
		if h.captureError != nil {
			return h.captureError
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
	target.InvalidateSession()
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

func TestWindowsHistorySelectionCapturesLateForeground(t *testing.T) {
	unavailable := errors.New("no eligible foreground editor")
	for _, scenario := range []struct {
		name         string
		initialError error
		lateError    error
	}{
		{name: "editor selected after showing without a target", initialError: unavailable},
		{name: "different editor selected after showing"},
		{name: "new foreground is ineligible", lateError: unavailable},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			initial := &testWindowTargetHost{captureError: scenario.initialError}
			late := &testWindowTargetHost{captureError: scenario.lateError}
			connections := []windowTargetConnection{initial, late}
			target := &WindowTarget{refreshSelectionTarget: true, open: func(context.Context) (windowTargetConnection, error) {
				if len(connections) == 0 {
					t.Fatal("selection tried to recapture after dispatch")
				}
				host := connections[0]
				connections = connections[1:]
				return host, nil
			}}
			t.Cleanup(target.Close)

			if err := target.Capture(t.Context()); !errors.Is(err, scenario.initialError) {
				t.Fatalf("initial capture returned %v", err)
			}
			target.Invalidate()
			lateWindow := "22"
			claimed, err := target.PasteNativeHistorySelection(t.Context(), protocol.DesktopCopyParams{}, &lateWindow)
			if late.expectedForeground == nil || *late.expectedForeground != lateWindow {
				t.Fatal("the native activation constraint was lost before the Host request")
			}
			if scenario.lateError != nil {
				if claimed || !errors.Is(err, scenario.lateError) || late.selection != 0 {
					t.Fatalf("ineligible foreground accepted: claimed=%v error=%v selections=%d", claimed, err, late.selection)
				}
			} else if !claimed || err != nil || late.selection != 1 {
				t.Fatalf("late target was not used once: claimed=%v error=%v selections=%d", claimed, err, late.selection)
			}
			if initial.selection != 0 || !initial.closed || !late.closed {
				t.Fatal("the obsolete target was used or a capture connection was retained")
			}
		})
	}
}

func TestWindowsNativeHistoryRequiresFreshAuthorizationAfterReconnect(t *testing.T) {
	unavailable := errors.New("foreground target not available")
	initial := &testWindowTargetHost{}
	failedCapture := &testWindowTargetHost{captureError: unavailable}
	authorized := &testWindowTargetHost{}
	editor := &testWindowTargetHost{}
	connections := []windowTargetConnection{initial, failedCapture, authorized, editor}
	target := &WindowTarget{refreshSelectionTarget: true, open: func(context.Context) (windowTargetConnection, error) {
		if len(connections) == 0 {
			t.Fatal("opened an unexpected target connection")
		}
		host := connections[0]
		connections = connections[1:]
		return host, nil
	}}
	t.Cleanup(target.Close)
	params := protocol.DesktopCopyParams{}
	lateWindow := "22"

	if claimed, err := target.PasteSelection(t.Context(), params); claimed || err != nil || len(connections) != 4 {
		t.Fatalf("shared paste implicitly captured a target: claimed=%v error=%v", claimed, err)
	}
	if err := target.Capture(t.Context()); err != nil {
		t.Fatal(err)
	}
	target.InvalidateSession()
	target.Invalidate() // Ordinary blur cannot clear a transport invalidation.
	if claimed, err := target.PasteNativeHistorySelection(t.Context(), params, &lateWindow); claimed || err != nil || len(connections) != 3 {
		t.Fatalf("native selection recaptured after reconnect: claimed=%v error=%v", claimed, err)
	}
	if err := target.Capture(t.Context()); !errors.Is(err, unavailable) {
		t.Fatalf("foreground capture returned %v", err)
	}
	if claimed, err := target.PasteNativeHistorySelection(t.Context(), params, &lateWindow); claimed || err != nil || len(connections) != 2 {
		t.Fatalf("failed capture reauthorized native selection: claimed=%v error=%v", claimed, err)
	}
	if err := target.Capture(t.Context()); err != nil {
		t.Fatal(err)
	}
	target.Invalidate()
	if claimed, err := target.PasteNativeHistorySelection(t.Context(), params, &lateWindow); !claimed || err != nil || editor.selection != 1 {
		t.Fatalf("authorized native selection rejected the late editor: claimed=%v error=%v", claimed, err)
	}
	if initial.selection != 0 || !initial.closed || authorized.selection != 0 || !authorized.closed || !failedCapture.closed || !editor.closed {
		t.Fatal("a previous target was used or retained")
	}
}

func TestWindowsNativeSelectionWithoutMouseActivationUsesOnlyTheExistingTarget(t *testing.T) {
	host := &testWindowTargetHost{}
	opens := 0
	target := &WindowTarget{refreshSelectionTarget: true, open: func(context.Context) (windowTargetConnection, error) {
		opens++
		return host, nil
	}}
	t.Cleanup(target.Close)
	params := protocol.DesktopCopyParams{}
	if claimed, err := target.PasteNativeHistorySelection(t.Context(), params, nil); claimed || err != nil || opens != 0 {
		t.Fatalf("a no-sample selection implicitly captured another editor: claimed=%v err=%v opens=%d", claimed, err, opens)
	}
	if err := target.Capture(t.Context()); err != nil {
		t.Fatal(err)
	}
	if claimed, err := target.PasteNativeHistorySelection(t.Context(), params, nil); !claimed || err != nil || opens != 1 || host.selection != 1 {
		t.Fatalf("a no-sample selection did not use its existing target: claimed=%v err=%v opens=%d selections=%d", claimed, err, opens, host.selection)
	}
}
