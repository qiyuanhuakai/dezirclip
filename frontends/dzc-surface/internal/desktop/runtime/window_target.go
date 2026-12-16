package runtime

import (
	"context"
	"errors"
	"net"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/qiyuanhuakai/dezirclip/clients/go/client"
	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
)

var errForegroundChanged = errors.New("paste foreground changed")

type windowTargetConnection interface {
	Call(context.Context, protocol.Method, any, string, any) error
	PasteWindowSelection(context.Context, protocol.DesktopCopyParams) error
	PasteWindowEmoji(context.Context, protocol.WindowEmojiParams) error
	Close() error
}

// WindowTarget owns the authenticated connection for a single foreground
// capture. It is independent of the connection blocked on event polling.
type WindowTarget struct {
	mu         sync.Mutex
	open       func(context.Context) (windowTargetConnection, error)
	host       windowTargetConnection
	closed     bool
	generation atomic.Uint64
	captured   atomic.Uint64
	handoff    func(context.Context) bool
}

func NewWindowTarget(owner *client.Client) *WindowTarget {
	return &WindowTarget{open: func(ctx context.Context) (windowTargetConnection, error) {
		return owner.DesktopConnection(ctx)
	}}
}

// Invalidate can be called by the event reader while capture is in flight.
func (t *WindowTarget) Invalidate() {
	t.generation.Add(1)
}

func (t *WindowTarget) NeedsCapture() bool {
	captured := t.captured.Load()
	return captured == 0 || captured != t.generation.Load()
}

func (t *WindowTarget) Capture(ctx context.Context) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.captureLocked(ctx, true)
}

// CapturePress runs on the UI thread before a macOS panel click. Give the
// Host a chance to revalidate the still-bound editor when the panel itself
// is frontmost. Invalidation, a busy target or a missed deadline preclude
// reuse. No application identity comes from the panel.
func (t *WindowTarget) CapturePress(ctx context.Context) {
	if !t.mu.TryLock() {
		t.Invalidate()
		return
	}
	defer t.mu.Unlock()
	probe, cancel := context.WithTimeout(ctx, 400*time.Millisecond)
	defer cancel()
	generation := t.captured.Load()
	if t.host != nil && t.generation.CompareAndSwap(generation, generation+1) {
		host := t.host
		t.host = nil
		_ = t.bindLocked(probe, host, generation+1, true)
		return
	}
	_ = t.captureLocked(probe, false)
}

func (t *WindowTarget) captureLocked(ctx context.Context, allowPrevious bool) error {
	if t.closed {
		return net.ErrClosed
	}

	generation := t.generation.Add(1)
	t.closeConnection()
	host, err := t.open(ctx)
	if err != nil {
		return err
	}
	return t.bindLocked(ctx, host, generation, allowPrevious)
}

func (t *WindowTarget) bindLocked(ctx context.Context, host windowTargetConnection, generation uint64, allowPrevious bool) error {
	// A desktop with no foreground editor can still show history and copy.
	var result protocol.OperationResult
	err := host.Call(ctx, protocol.MethodDesktopWindowTarget, protocol.WindowTargetParams{AllowPrevious: &allowPrevious}, "OperationResult", &result)
	if err == nil {
		err = ctx.Err()
	}
	if err != nil || !result.Performed || generation != t.generation.Load() {
		host.Close()
		return err
	}
	t.host = host
	t.captured.Store(generation)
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
		t.Invalidate()
		t.closeConnection()
	}
}

// SetPanelHandoff releases a panel's keyboard grab after claiming its target.
// Ordinary blur events still invalidate any unclaimed destination.
func (t *WindowTarget) SetPanelHandoff(handoff func(context.Context) bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.handoff = handoff
}

// PasteSelection and PasteEmoji report whether the target was claimed. A
// claimed target is consumed even when dispatch fails or its outcome is unknown.
func (t *WindowTarget) PasteSelection(ctx context.Context, params protocol.DesktopCopyParams) (bool, error) {
	return t.paste(ctx, func(host windowTargetConnection) error {
		return host.PasteWindowSelection(ctx, params)
	})
}

// ForegroundSelection binds one direct click in a passive window. The local
// handle can only reject a changed destination; the Host supplies the complete
// identity and must still verify it before sending input.
func (t *WindowTarget) ForegroundSelection(hwnd uintptr, foreground func() uintptr) func(context.Context, protocol.DesktopCopyParams) error {
	generation := t.generation.Load()
	return func(ctx context.Context, params protocol.DesktopCopyParams) error {
		t.mu.Lock()
		accepted := !t.closed && t.generation.CompareAndSwap(generation, generation+1)
		if accepted {
			t.closeConnection()
		}
		t.mu.Unlock()
		if !accepted {
			return errForegroundChanged
		}
		if hwnd == 0 || foreground() != hwnd {
			return errForegroundChanged
		}
		ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
		defer cancel()
		host, err := t.open(ctx)
		if err != nil {
			return err
		}
		defer host.Close()
		scope := protocol.LibraryStateParams{ServiceInstanceId: params.ServiceInstanceId, ExpectedEpoch: params.ExpectedEpoch}
		var target protocol.QueueTarget
		if err := host.Call(ctx, protocol.MethodDesktopPasteTarget, scope, "QueueTarget", &target); err != nil {
			return err
		}
		if target.X11 != nil && target.Windows == nil && target.Wayland == nil {
			// Capture only the current X11 focus, never the previous window.
			// The Host verifies its owner and consumes the capture once.
			if uintptr(*target.X11) != hwnd || foreground() != hwnd {
				return errForegroundChanged
			}
			var captured protocol.OperationResult
			if err := host.Call(ctx, protocol.MethodDesktopWindowTarget, protocol.WindowTargetParams{}, "OperationResult", &captured); err != nil {
				return err
			}
			if !captured.Performed || foreground() != hwnd || t.generation.Load() != generation+1 {
				return errForegroundChanged
			}
			return host.PasteWindowSelection(ctx, params)
		}
		if target.Windows == nil || target.X11 != nil || target.Wayland != nil || target.Windows.Hwnd != strconv.FormatUint(uint64(hwnd), 10) ||
			foreground() != hwnd || t.generation.Load() != generation+1 {
			return errForegroundChanged
		}
		// This request cannot restore focus. The Host rechecks the supplied
		// identity at preparation and delivery and retains the configured paste method.
		params.ExpectedPasteTarget = target.Windows
		var result protocol.OperationResult
		if err := host.Call(ctx, protocol.MethodDesktopWindowPaste, params, "OperationResult", &result); err != nil {
			return err
		}
		if !result.Performed {
			return client.ErrProtocol
		}
		return nil
	}
}

func (t *WindowTarget) PasteEmoji(ctx context.Context, params protocol.WindowEmojiParams) (bool, error) {
	return t.paste(ctx, func(host windowTargetConnection) error {
		return host.PasteWindowEmoji(ctx, params)
	})
}

// TryInsert keeps the captured session for clipboard delivery only if the Host
// explicitly declines before dispatch. A claimed input is never retried.
func (t *WindowTarget) TryInsert(ctx context.Context, params protocol.DesktopCopyParams, before func() bool) (bool, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	generation := t.captured.Load()
	if t.host == nil || generation != t.generation.Load() {
		return false, nil
	}
	var ready protocol.OperationResult
	params.Paste = true
	if err := t.host.Call(ctx, protocol.MethodDesktopWindowCanInsert, params, "OperationResult", &ready); err != nil || !ready.Performed {
		return false, err
	}
	if !t.generation.CompareAndSwap(generation, generation+1) {
		return false, context.Canceled
	}
	defer t.closeConnection()
	if ctx.Err() != nil || !before() {
		return false, context.Canceled
	}
	delivery, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
	defer cancel()
	return true, t.host.PasteWindowSelection(delivery, params)
}

func (t *WindowTarget) PasteCurrent(ctx context.Context, params protocol.LibraryStateParams, before func() bool) (bool, error) {
	var result protocol.OperationResult
	_, err := t.paste(ctx, func(host windowTargetConnection) error {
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

func (t *WindowTarget) paste(ctx context.Context, dispatch func(windowTargetConnection) error) (bool, error) {
	t.mu.Lock()
	generation := t.captured.Load()
	if t.host == nil || !t.generation.CompareAndSwap(generation, generation+1) {
		t.mu.Unlock()
		return false, nil
	}
	if t.handoff == nil {
		defer t.mu.Unlock()
		defer t.closeConnection()
		return true, dispatch(t.host)
	}
	host, handoff := t.host, t.handoff
	t.host = nil
	t.mu.Unlock()
	defer host.Close()
	// Never hold the connection lock across an AppKit callback. The Host
	// rechecks the foreground process immediately before sending input.
	if ctx.Err() != nil || !handoff(ctx) || ctx.Err() != nil {
		return false, ctx.Err()
	}
	return true, dispatch(host)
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
