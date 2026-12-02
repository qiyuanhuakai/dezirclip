package main

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/egoist/mygo"
	"github.com/qiyuanhuakai/dezirclip/clients/go/client"
	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/internal/desktop/platform"
)

type nativeRowAction string

const (
	nativeCopy      nativeRowAction = "copy"
	nativeRichCopy  nativeRowAction = "rich-copy"
	nativePaste     nativeRowAction = "paste"
	nativeRichPaste nativeRowAction = "rich-paste"
	nativeBase64    nativeRowAction = "base64"
	nativeOpen      nativeRowAction = "open"
	nativeShare     nativeRowAction = "share"
	nativePin       nativeRowAction = "pin"
	nativeDelete    nativeRowAction = "delete"
)

func (n *nativeMain) hideWindow() {
	if n.window != nil {
		n.shell.hideMain(n.window)
	}
}

func (n *nativeMain) openClearHistory() {
	if n.session != nil && !n.mutating && !n.failed && n.history.State().ServiceInstanceId != "" {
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

func (n *nativeMain) rowAction(row protocol.DesktopEntry, generation uint64, action nativeRowAction) {
	if n.session == nil || n.history.Generation() != generation || n.mutating || n.failed {
		return
	}
	reveal := false
	if nativeConcealed(row) && action != nativePin && action != nativeDelete {
		if !n.canUseProtectedRow(row) {
			n.notice = n.text("privacy_reveal_first", "Reveal the sensitive entry first")
			return
		}
		reveal = true
	}
	n.mutating, n.notice = true, ""
	n.closePreview()
	session, state, preferences := n.session, n.history.State(), n.preferences
	fromTagLibrary := n.tagLibrary != nil
	deleteAfterPaste := !fromTagLibrary && preferences["app.delete_after_paste"] == "true"

	timeout := 4 * time.Second
	switch action {
	case nativeOpen:
		timeout = nativeExternalApplicationTimeout
	case nativeShare:
		timeout = 16 * time.Second
	}
	go func() {
		ctx, cancel := context.WithTimeout(session, timeout)
		defer cancel()
		pasted, notice, err := n.runRowAction(ctx, row, state, preferences, action, reveal, deleteAfterPaste)
		n.update(session, func() {
			n.mutating = false
			if err != nil {
				if action == nativeShare {
					n.notice = n.text("native_share_unavailable", "Sharing is unavailable")
				} else {
					n.notice = n.text("privacy_action_failed", "Clipboard action failed")
				}
				return
			}
			n.notice = notice
			if pasted {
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

func (n *nativeMain) dropFiles(paths []string) {
	state := n.history.State()
	if n.session == nil || n.failed || state.ServiceInstanceId == "" || len(paths) == 0 || len(paths) > 256 {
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

func (n *nativeMain) runRowAction(ctx context.Context, row protocol.DesktopEntry, state protocol.RuntimeState, preferences map[string]string, action nativeRowAction, reveal, deleteAfterPaste bool) (bool, string, error) {
	switch action {
	case nativeShare:
		_, err := n.library.ShareEntry(ctx, protocol.ShareEntryParams{
			Id: row.Id, ServiceInstanceId: state.ServiceInstanceId, ExpectedEpoch: state.PrivacyEpoch, Reveal: reveal,
		})
		return false, "", err
	case nativeOpen:
		err := n.library.OpenEntry(ctx, protocol.ExternalOpenParams{
			Id: row.Id, ServiceInstanceId: state.ServiceInstanceId, ExpectedEpoch: state.PrivacyEpoch, Reveal: reveal,
		})
		return false, "", err
	case nativePin, nativeDelete:
		params := protocol.DesktopMutationParams{
			Id: row.Id, ServiceInstanceId: state.ServiceInstanceId, ExpectedEpoch: state.PrivacyEpoch, Action: string(action),
		}
		if action == nativePin {
			pinned := !row.IsPinned
			params.Pinned = &pinned
		}
		_, err := n.library.MutateEntry(ctx, params)
		return false, "", err
	default:
		return n.transferRow(ctx, row.Id, state, preferences, action, reveal, deleteAfterPaste)
	}
}

func (n *nativeMain) transferRow(ctx context.Context, id int64, state protocol.RuntimeState, preferences map[string]string, action nativeRowAction, reveal, deleteAfterPaste bool) (bool, string, error) {
	params := protocol.DesktopCopyParams{Id: id, ServiceInstanceId: state.ServiceInstanceId, ExpectedEpoch: state.PrivacyEpoch, Reveal: reveal}
	wayland := platform.NativeWayland()
	if !wayland && (action == nativePaste || action == nativeRichPaste) {
		paste, err := n.canAutoPaste(ctx)
		if err != nil {
			return false, "", err
		}
		params.Paste = paste
	}
	if action == nativeRichPaste || action == nativeRichCopy {
		withFormat := true
		params.WithFormat = &withFormat
	}
	if action == nativeBase64 {
		base64 := true
		params.ImageAsBase64 = &base64
	}
	if params.Paste {
		params.DeleteAfterUse = &deleteAfterPaste
	}
	outcome, err := n.actions.CopyEntry(ctx, params)
	if err != nil {
		err = n.copyForegroundFallback(ctx, err, protocol.MethodDesktopClipboardOffer, params, params.ServiceInstanceId, params.ExpectedEpoch)
		if err != nil {
			return false, "", err
		}
		outcome = "completed"
	}
	if outcome == "target_required" && params.Paste {
		// The Host guarantees that this outcome preceded dispatch. Retry only as a copy.
		params.Paste, params.DeleteAfterUse = false, nil
		outcome, err = n.actions.CopyEntry(ctx, params)
		if err != nil {
			return false, "", err
		}
	}
	if outcome != "completed" {
		return false, "", errors.New("unexpected clipboard action outcome")
	}
	if params.Paste {
		return true, "", nil
	}
	if wayland && (action == nativePaste || action == nativeRichPaste) {
		pasted, err := n.actions.target.PasteCurrent(ctx, protocol.LibraryStateParams{
			ServiceInstanceId: state.ServiceInstanceId, ExpectedEpoch: state.PrivacyEpoch,
		}, func() bool {
			hidden := make(chan bool, 1)
			mygo.RunOnMain(func() {
				if ctx.Err() != nil || !n.window.IsVisible() || n.history.State().PrivacyEpoch != state.PrivacyEpoch ||
					n.history.State().ServiceInstanceId != state.ServiceInstanceId {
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
		if err != nil {
			return false, "", err
		}
		if pasted {
			return true, "", nil
		}
	}
	return false, mainLanguage(preferences["app.language"]).text("screenshot_captured"), nil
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
