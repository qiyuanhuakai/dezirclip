package main

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/egoist/mygo"
	"github.com/qiyuanhuakai/dezirclip/clients/go/client"
	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/history"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/internal/desktop/platform"
)

func (n *nativeMain) hideWindow() {
	if n.window != nil {
		n.shell.hideMain(n.window)
	}
}

func (n *nativeMain) openClearHistory() {
	if n.session != nil && !n.mutating && !n.history.Failed() && n.history.State().ServiceInstanceId != "" {
		n.resetPreviewSelection()
		n.clearHistoryOpen = true
	}
}

func (n *nativeMain) clearHistory() {
	if n.session == nil || n.mutating || n.history.State().ServiceInstanceId == "" {
		return
	}
	n.mutating, n.notice = true, ""
	session, state := n.session, n.history.State()
	go func() {
		ctx, cancel := context.WithTimeout(session, 4*time.Second)
		defer cancel()
		err := n.library.ClearHistory(ctx, state.PrivacyEpoch)
		n.update(session, func() {
			n.mutating = false
			if err != nil {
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
	n.closePreview()
	ports := history.ActionPorts{
		Copy: n.copyHistoryEntry, CanAutoPaste: n.canAutoPaste, PasteCurrent: n.pasteHistoryClipboard,
		Open: n.library.OpenEntry, Share: n.library.ShareEntry, Mutate: n.library.MutateEntry,
		VerifyDeletion: func(ctx context.Context, scope protocol.LibraryStateParams) error {
			return n.verifyHistoryDeletion(ctx, ref, scope)
		},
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

func (n *nativeMain) verifyHistoryDeletion(ctx context.Context, ref history.EntryRef, scope protocol.LibraryStateParams) error {
	status, err := n.library.Status(ctx)
	if err != nil {
		return err
	}
	if status.State.ServiceInstanceId != scope.ServiceInstanceId || status.State.PrivacyEpoch != scope.ExpectedEpoch {
		return history.ErrActionSuperseded
	}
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
	state := n.history.State()
	if n.session == nil || n.history.Failed() || state.ServiceInstanceId == "" || len(paths) == 0 || len(paths) > 256 {
		return
	}
	unique := make(map[string]struct{}, len(paths))
	files := make([]string, 0, len(paths))
	for _, path := range paths {
		if _, ok := unique[path]; !ok {
			unique[path] = struct{}{}
			files = append(files, path)
		}
	}
	params := protocol.FileDropParams{
		Paths: files, ServiceInstanceId: state.ServiceInstanceId, ExpectedEpoch: state.PrivacyEpoch,
	}
	session := n.session
	go func() {
		ctx, cancel := context.WithTimeout(session, 4*time.Second)
		defer cancel()
		saved, err := n.library.dropFiles(ctx, params)
		switch {
		case err != nil:
			n.update(session, func() { n.notice = n.text("native_drop_failed") })
		case saved:
			n.update(session, func() { n.notice = n.text("native_drop_saved") })
		}
	}()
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
	return n.actions.target.PasteCurrent(ctx, scope, func() bool {
		hidden := make(chan bool, 1)
		mygo.RunOnMain(func() {
			state := n.history.State()
			if ctx.Err() != nil || !n.window.IsVisible() || state.PrivacyEpoch != scope.ExpectedEpoch ||
				state.ServiceInstanceId != scope.ServiceInstanceId {
				hidden <- false
				return
			}
			n.shell.hideMain(n.window)
			hidden <- true
		})
		select {
		case ready := <-hidden:
			return ready
		case <-ctx.Done():
			return false
		}
	})
}

func (n *nativeMain) copyForegroundFallback(
	ctx context.Context, previous error, method protocol.Method, params any, instance string, epoch uint64,
) error {
	var remote *client.RemoteError
	if !platform.NativeWayland() || !errors.As(previous, &remote) || remote.Code != protocol.WireErrorCodeUnsupportedCapability {
		return previous
	}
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
			n.history.State().ServiceInstanceId != instance || n.history.State().PrivacyEpoch != epoch {
			return
		}
		err = mygo.Clipboard.Write(data)
	})
	return err
}

func (n *nativeMain) canAutoPaste(ctx context.Context) (bool, error) {
	raw, err := n.library.Platform(ctx)
	if err != nil {
		return false, err
	}
	type capability struct {
		Availability struct{ Status string }
	}
	var platform struct {
		NativeWayland bool `json:"native_wayland"`
		Write         capability
		AutoPaste     capability `json:"auto_paste"`
	}
	if json.Unmarshal(raw, &platform) != nil || platform.Write.Availability.Status != "available" {
		return false, errors.New("clipboard write unavailable")
	}
	if platform.AutoPaste.Availability.Status == "" {
		return false, errors.New("automatic paste capability unavailable")
	}
	return !platform.NativeWayland && platform.AutoPaste.Availability.Status == "available", nil
}
