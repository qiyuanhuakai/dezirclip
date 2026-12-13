package main

import (
	"context"
	"errors"
	"runtime"
	"time"

	"github.com/egoist/mygo"
	"github.com/qiyuanhuakai/dezirclip/clients/go/client"
	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/filetransfer"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/history"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/historyhost"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/internal/desktop/platform"
)

type historyPasteSelection func(context.Context, protocol.DesktopCopyParams) error

func (n *nativeMain) capturePassiveTarget() {
	if n.session != nil && n.window != nil && !platform.WindowFocused(n.window) && n.actions != nil && n.actions.target != nil {
		n.actions.target.CapturePress(n.session)
	}
}

func (n *nativeMain) hideWindow() {
	if n.window != nil {
		n.shell.hideMain(n.window)
	}
}

func (n *nativeMain) openClearHistory() {
	if n.session != nil && !n.mutating && n.history.RequestClear() {
		n.focusForInteraction()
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
	n.rowActionWithPaste(row, generation, action, nil)
}

func (n *nativeMain) rowActionWithPaste(row protocol.DesktopEntry, generation uint64, action history.RowAction, paste historyPasteSelection) {
	ref := n.history.Reference(row.Id, generation)
	if !n.history.IsCurrent(ref) || n.session == nil || n.mutating || n.history.Failed() {
		return
	}
	if runtime.GOOS != "darwin" && paste == nil && (action == history.Paste || action == history.PasteFormatted) &&
		n.shell != nil && n.shell.passivePointer && n.window != nil && !platform.WindowFocused(n.window) {
		return
	}
	reveal := nativeConcealed(row) && action.NeedsContent()
	if reveal && !n.canUseProtectedRow(row) {
		n.notice = n.text("privacy_reveal_first", "Reveal the sensitive entry first")
		n.syncNativeView()
		return
	}
	n.startRowAction(ref, action, reveal, false, paste)
}

func (n *nativeMain) startRowAction(ref history.EntryRef, action history.RowAction, reveal, confirmedDelete bool, paste historyPasteSelection) {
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
	n.closePreview()
	entries := historyhost.NewEntries(n.library.owner)
	ports := entries.Ports()
	if n.shell != nil && n.shell.sharePicker != nil {
		ports.Share = func(ctx context.Context, request protocol.ShareEntryParams) (bool, error) {
			return n.shareWithPicker(ctx, session, ref, request)
		}
	}
	ports.Copy = n.copyHistoryEntry
	if paste != nil {
		ports.Copy = func(ctx context.Context, params protocol.DesktopCopyParams) (string, error) {
			if !params.Paste {
				return n.copyHistoryEntry(ctx, params)
			}
			if err := paste(ctx, params); err != nil {
				return "", err
			}
			return "completed", nil
		}
	}
	ports.CanAutoPaste = n.canAutoPaste
	ports.TryInsert = func(ctx context.Context, params protocol.DesktopCopyParams) (bool, error) {
		return n.actions.target.TryInsert(ctx, params, n.handoffHistory(ctx, protocol.LibraryStateParams{ServiceInstanceId: params.ServiceInstanceId, ExpectedEpoch: params.ExpectedEpoch}))
	}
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
				case errors.Is(err, client.ErrManualPaste):
					n.notice = n.manualPasteNotice()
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
				if action == history.Paste || action == history.PasteFormatted {
					n.notice = n.manualPasteNotice()
				}
			}
			if outcome == history.ActionPasted {
				if !fromTagLibrary {
					n.setClipboardQuery("")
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

func (n *nativeMain) manualPasteNotice() string {
	if runtime.GOOS == "darwin" {
		return n.text("mac_manual_paste")
	}
	return n.text("paste_manual")
}

func (n *nativeMain) copyHistoryEntry(ctx context.Context, params protocol.DesktopCopyParams) (string, error) {
	outcome, err := n.actions.CopyEntry(ctx, params)
	if err == nil {
		return outcome, nil
	}
	if err = n.copyForegroundFallback(ctx, err, protocol.MethodDesktopClipboardOffer, params, params.ServiceInstanceId, params.ExpectedEpoch); err != nil {
		return "", err
	}
	return "completed", nil
}

func (n *nativeMain) pasteHistoryClipboard(ctx context.Context, scope protocol.LibraryStateParams) (bool, error) {
	return n.actions.target.PasteCurrent(ctx, scope, n.handoffHistory(ctx, scope))
}

func (n *nativeMain) handoffHistory(ctx context.Context, scope protocol.LibraryStateParams) func() bool {
	return func() bool {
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
	}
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
