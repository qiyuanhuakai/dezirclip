package runtime

import (
	"context"
	"net"
	goRuntime "runtime"
	"sync"
	"sync/atomic"
	"time"

	"github.com/qiyuanhuakai/dezirclip/clients/go/client"
	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
)

type windowTargetConnection interface {
	Call(context.Context, protocol.Method, any, string, any) error
	PasteWindowSelection(context.Context, protocol.DesktopCopyParams) error
	PasteWindowEmoji(context.Context, protocol.WindowEmojiParams) error
	Close() error
}

const (
	windowTargetReauthorizationRequired = 1
	windowTargetGenerationStep          = 2
)

// WindowTarget owns the authenticated connection for a single foreground
// capture. It is independent of the connection blocked on event polling.
type WindowTarget struct {
	mu                     sync.Mutex
	open                   func(context.Context) (windowTargetConnection, error)
	host                   windowTargetConnection
	closed                 bool
	refreshSelectionTarget bool
	generation             atomic.Uint64
	captured               atomic.Uint64
}

func NewWindowTarget(owner *client.Client) *WindowTarget {
	return &WindowTarget{
		open: func(ctx context.Context) (windowTargetConnection, error) {
			return owner.DesktopConnection(ctx)
		},
		refreshSelectionTarget: goRuntime.GOOS == "windows",
	}
}

// Invalidate retires the current focus target without revoking the session.
func (t *WindowTarget) Invalidate() {
	t.generation.Add(windowTargetGenerationStep)
}

// InvalidateSession also blocks implicit recapture until a show or focus
// operation succeeds with a fresh authenticated target.
func (t *WindowTarget) InvalidateSession() {
	for {
		generation := t.generation.Load()
		next := (generation + windowTargetGenerationStep) | windowTargetReauthorizationRequired
		if t.generation.CompareAndSwap(generation, next) {
			return
		}
	}
}

func (t *WindowTarget) NeedsCapture() bool {
	captured := t.captured.Load()
	return captured == 0 || captured != t.generation.Load()
}

func (t *WindowTarget) Capture(ctx context.Context) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.captureLocked(ctx, true, nil)
}

func (t *WindowTarget) captureLocked(ctx context.Context, reauthorize bool, expectedForeground *string) error {
	if t.closed {
		return net.ErrClosed
	}

	generation := t.generation.Add(windowTargetGenerationStep)
	t.closeConnection()
	if !reauthorize && generation&windowTargetReauthorizationRequired != 0 {
		return nil
	}
	host, err := t.open(ctx)
	if err != nil {
		return err
	}
	// A desktop with no foreground editor can still show history and copy.
	allowPrevious := true
	var result protocol.OperationResult
	err = host.Call(ctx, protocol.MethodDesktopWindowTarget, protocol.WindowTargetParams{
		AllowPrevious: &allowPrevious, ExpectedForegroundBeforeActivation: expectedForeground,
	}, "OperationResult", &result)
	authorized := generation &^ windowTargetReauthorizationRequired
	if err != nil || !result.Performed || !t.generation.CompareAndSwap(generation, authorized) {
		host.Close()
		return err
	}
	t.host = host
	t.captured.Store(authorized)
	return nil
}

func (t *WindowTarget) KeepAlive(ctx context.Context) {
	if !t.mu.TryLock() {
		return
	}
	defer t.mu.Unlock()
	if t.host == nil || t.NeedsCapture() {
		return
	}
	var state protocol.RuntimeState
	if t.host.Call(ctx, protocol.MethodHealth, struct{}{}, "RuntimeState", &state) != nil {
		if ctx.Err() == nil {
			t.InvalidateSession()
		} else {
			t.Invalidate()
		}
		t.closeConnection()
	}
}

// PasteSelection and PasteEmoji report whether the target was claimed. A
// claimed target is consumed even when dispatch fails or its outcome is unknown.
func (t *WindowTarget) PasteSelection(ctx context.Context, params protocol.DesktopCopyParams) (bool, error) {
	return t.pasteSelection(ctx, params, false, nil)
}

func (t *WindowTarget) PasteNativeHistorySelection(ctx context.Context, params protocol.DesktopCopyParams, expectedForeground *string) (bool, error) {
	if expectedForeground == nil {
		return t.PasteSelection(ctx, params)
	}
	if !t.refreshSelectionTarget {
		return false, nil
	}
	return t.pasteSelection(ctx, params, true, expectedForeground)
}

func (t *WindowTarget) pasteSelection(ctx context.Context, params protocol.DesktopCopyParams, refresh bool, expectedForeground *string) (bool, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	// A Windows history click may keep the editor in the foreground. OnFocus
	// cannot refresh the earlier summon target in that case.
	if refresh {
		if err := t.captureLocked(ctx, false, expectedForeground); err != nil {
			return false, err
		}
	}
	return t.pasteLocked(func(host windowTargetConnection) error {
		return host.PasteWindowSelection(ctx, params)
	})
}

func (t *WindowTarget) PasteEmoji(ctx context.Context, params protocol.WindowEmojiParams) (bool, error) {
	return t.paste(func(host windowTargetConnection) error {
		return host.PasteWindowEmoji(ctx, params)
	})
}

func (t *WindowTarget) PasteCurrent(ctx context.Context, params protocol.LibraryStateParams, before func() bool) (bool, error) {
	var result protocol.OperationResult
	_, err := t.paste(func(host windowTargetConnection) error {
		if !before() {
			return ctx.Err()
		}
		// Hiding the history window stops its visible session. Complete the
		// already claimed paste with its own bounded context after the handoff.
		pasteCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Second)
		defer cancel()
		return host.Call(pasteCtx, protocol.MethodDesktopWindowPasteCurrent, params, "OperationResult", &result)
	})
	return result.Performed, err
}

func (t *WindowTarget) paste(dispatch func(windowTargetConnection) error) (bool, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.pasteLocked(dispatch)
}

func (t *WindowTarget) pasteLocked(dispatch func(windowTargetConnection) error) (bool, error) {
	generation := t.captured.Load()
	if t.host == nil || !t.generation.CompareAndSwap(generation, generation+windowTargetGenerationStep) {
		return false, nil
	}
	defer t.closeConnection()
	return true, dispatch(t.host)
}

func (t *WindowTarget) Close() {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.closed = true
	t.Invalidate()
	t.closeConnection()
}

func (t *WindowTarget) closeConnection() {
	if t.host != nil {
		t.host.Close()
		t.host = nil
	}
}
