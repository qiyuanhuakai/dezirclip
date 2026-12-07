package main

import (
	"context"
	"errors"
	"time"

	"github.com/egoist/mygo"
	"github.com/qiyuanhuakai/dezirclip/clients/go/client"
	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/filetransfer"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/history"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/historyhost"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/internal/desktop/platform"
)

func (n *nativeMain) hideWindow() {
	if n.window != nil {
		n.shell.hideMain(n.window)
	}
}

func (n *nativeMain) openClearHistory() {
	if n.session != nil && !n.mutating && n.history.RequestClear() {
		n.resetPreviewSelection()
	}
}

func (n *nativeMain) clearHistory(confirmation *history.ClearConfirmation) {
	authority, confirmed := n.history.ConfirmClear(confirmation)
	if !confirmed || n.session == nil || n.mutating {
		return
	}
	n.mutating, n.notice = true, ""
	session := n.session
	go func() {
		ctx, cancel := context.WithTimeout(session, 4*time.Second)
		defer cancel()
		err := n.library.edit(ctx, protocol.MethodDesktopHistoryClear, authority)
		n.update(session, func() {
			n.mutating = false
			if err != nil && n.history.ClearAuthorityCurrent(authority) {
				n.notice = n.text("native_setting_save_failed")
			}
		})
	}()
}

func (n *nativeMain) rowAction(row protocol.DesktopEntry, generation uint64, action history.RowAction) {
	ref := n.history.Reference(row.Id, generation)
	if !n.history.IsCurrent(ref) || n.session == nil || n.mutating || n.history.Failed() {
		return
	}
	reveal := nativeConcealed(row) && action.NeedsContent()
	if reveal && !n.canUseProtectedRow(row) {
		n.notice = n.text("privacy_reveal_first", "Reveal the sensitive entry first")
		return
	}
	n.startRowAction(ref, action, reveal, false)
}

func (n *nativeMain) startRowAction(ref history.EntryRef, action history.RowAction, reveal, confirmedDelete bool) {
	session := n.session
	if session == nil || n.mutating {
		return
	}
	fromTagLibrary := n.tagLibrary != nil
	request, ready := n.history.BeginAction(ref, action, history.ActionOptions{
		Reveal: reveal, Wayland: platform.NativeWayland(),
		DeleteAfterPaste: !fromTagLibrary && n.preferences["app.delete_after_paste"] == "true",
		ConfirmedDelete:  confirmedDelete,
	})
	if !ready {
		return
	}
	n.mutating, n.notice = true, ""
	expectedForeground, canPaste := n.takeHistoryActivation()
	var foregroundBeforePreviewClose uintptr
	tracePaste := historyPasteDiagnosticsEnabled && action == history.Paste
	if tracePaste {
		foregroundBeforePreviewClose = historyForegroundWindow()
	}
	n.closePreview()
	if tracePaste {
		expected := "none"
		if expectedForeground != nil {
			expected = *expectedForeground
		}
		historyPasteDiagnostic("selection sampled=%s usable=%t foreground-before-close=%d foreground-after-close=%d",
			expected, canPaste, foregroundBeforePreviewClose, historyForegroundWindow())
	}
	entries := historyhost.NewEntries(n.library.owner)
	ports := entries.Ports()
	ports.Copy = func(ctx context.Context, params protocol.DesktopCopyParams) (string, error) {
		if tracePaste {
			historyPasteDiagnostic("dispatch paste=%t", params.Paste)
		}
		if params.Paste && !canPaste {
			return "target_required", nil
		}
		return n.copyHistoryEntry(ctx, params, expectedForeground)
	}
	ports.CanAutoPaste = n.canAutoPaste
	ports.PasteCurrent = n.pasteHistoryClipboard
	ports.VerifyDeletion = func(ctx context.Context, scope protocol.LibraryStateParams) error {
		if err := entries.Verify(ctx, scope); err != nil {
			return err
		}
		return n.verifyHistoryDeletion(ctx, ref)
	}
	go func() {
		outcome, err := history.ExecuteAction(session, request, ports)
		n.update(session, func() {
			if !n.history.EndAction(request) {
				return
			}
			n.mutating = false
			if err != nil {
				switch {
				case errors.Is(err, history.ErrActionSuperseded):
					n.notice = n.text("tag_selection_changed")
				case action == history.Share:
					n.notice = n.text("native_share_unavailable", "Sharing is unavailable")
				default:
					n.notice = n.text("privacy_action_failed", "Clipboard action failed")
				}
				return
			}
			if outcome == history.ActionCopied {
				n.notice = n.text("screenshot_captured")
			}
			if outcome == history.ActionPasted {
				if !fromTagLibrary {
					n.query = ""
				}
				if !n.pinned {
					n.shell.hideMain(n.window)
				}
			}
		})
	}()
}

func (n *nativeMain) verifyHistoryDeletion(ctx context.Context, ref history.EntryRef) error {
	result := make(chan bool, 1)
	mygo.RunOnMain(func() {
		result <- ctx.Err() == nil && n.window != nil && n.window.IsVisible() && n.window.IsFocused() && n.history.IsCurrent(ref)
	})
	select {
	case current := <-result:
		if !current {
			return history.ErrActionSuperseded
		}
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (n *nativeMain) dropFiles(paths []string) {
	if n.session == nil || n.history.Failed() {
		return
	}
	request, ok := filetransfer.PrepareDrop(n.history.State(), paths)
	if !ok {
		return
	}
	session := n.session
	go func() {
		saved, err := request.Run(session, n.library.dropFiles)
		if err == nil && !saved {
			return
		}
		n.update(session, func() {
			if !request.Current(n.history.State()) {
				return
			}
			if err != nil {
				n.notice = n.text("native_drop_failed")
			} else {
				n.notice = n.text("native_drop_saved")
			}
		})
	}()
}

func (n *nativeMain) copyHistoryEntry(ctx context.Context, params protocol.DesktopCopyParams, expectedForeground *string) (string, error) {
	outcome, err := n.actions.copyNativeHistoryEntry(ctx, params, expectedForeground)
	if err == nil {
		return outcome, nil
	}
	if err = n.copyForegroundFallback(ctx, err, protocol.MethodDesktopClipboardOffer, params, params.ServiceInstanceId, params.ExpectedEpoch); err != nil {
		return "", err
	}
	return "completed", nil
}

func (n *nativeMain) pasteHistoryClipboard(ctx context.Context, scope protocol.LibraryStateParams) (bool, error) {
	return n.actions.target.PasteCurrent(ctx, scope, func() bool {
		handedOff := false
		mygo.RunOnMain(func() {
			state := n.history.State()
			if ctx.Err() != nil || !n.window.IsVisible() || state.PrivacyEpoch != scope.ExpectedEpoch ||
				state.ServiceInstanceId != scope.ServiceInstanceId {
				return
			}
			// Hiding ends the visible session synchronously. The claimed
			// target completes the paste using its own bounded context.
			n.shell.hideMain(n.window)
			handedOff = true
		})
		return handedOff
	})
}

func (n *nativeMain) copyForegroundFallback(
	ctx context.Context, previous error, method protocol.Method, params any, instance string, epoch uint64,
) error {
	var remote *client.RemoteError
	if !platform.NativeWayland() || !errors.As(previous, &remote) || remote.Code != protocol.WireErrorCodeUnsupportedCapability {
		return previous
	}
	return n.copyForeground(ctx, method, params, instance, epoch, nil)
}

func (n *nativeMain) copyForeground(ctx context.Context, method protocol.Method, params any, instance string, epoch uint64, current func() bool) error {
	owner, err := n.library.owner.DesktopConnection(ctx)
	if err != nil {
		return err
	}
	defer owner.Close()
	offer, err := owner.ReadClipboardOffer(ctx, method, params, instance, epoch)
	if err != nil {
		return err
	}
	data, err := platform.DecodeClipboardOffer(offer)
	if err != nil {
		return err
	}
	err = errors.New("clipboard requires the focused window")
	mygo.RunOnMain(func() {
		if ctx.Err() != nil || n.window == nil || !n.window.IsFocused() || !n.window.IsVisible() ||
			n.history.State().ServiceInstanceId != instance || n.history.State().PrivacyEpoch != epoch ||
			current != nil && !current() {
			return
		}
		err = mygo.Clipboard.Write(data)
	})
	return err
}

func (n *nativeMain) canAutoPaste(ctx context.Context) (bool, error) {
	report, err := n.library.Platform(ctx)
	if err != nil {
		return false, err
	}
	if !report.Write.Available() {
		return false, errors.New("clipboard write unavailable")
	}
	if report.AutoPaste.Availability.Status == "" {
		return false, errors.New("automatic paste capability unavailable")
	}
	return !report.NativeWayland && report.AutoPaste.Available(), nil
}
