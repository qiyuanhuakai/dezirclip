package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/history"
)

func hostedVerification() bool {
	return os.Getenv("GITHUB_ACTIONS") == "true" && os.Getenv("RUNNER_ENVIRONMENT") == "github-hosted"
}

// Exercise the signed bundle on a disposable runner with the isolated profile
// seeded by verifyDarwinHistory. No Accessibility or screen recording grant.
func verifyDarwinWindow(n *nativeMain) error {
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	wait := func(label string, ready func() bool) error {
		for ctx.Err() == nil {
			ok := false
			mygo.RunOnMain(func() { ok = ready() })
			if ok {
				fmt.Println("verified", label)
				return nil
			}
			time.Sleep(50 * time.Millisecond)
		}
		return fmt.Errorf("timeout checking %s", label)
	}
	if err := wait("Core Text settings catalog", func() bool {
		if n.fontChoices == nil {
			if !n.fontsFailed {
				n.findFonts()
			}
			return false
		}
		return len(n.fontChoices.main) > 0 && len(n.fontChoices.mono) > 0
	}); err != nil {
		return err
	}
	if _, err := n.canAutoPaste(ctx); err != nil {
		return fmt.Errorf("platform capability report: %w", err)
	}
	fmt.Println("verified pasteboard access and Accessibility probe")
	// Change the pasteboard through the authenticated helper so that this
	// write cannot race a second capture and retire the card under test.
	var state protocol.RuntimeState
	mygo.RunOnMain(func() { state = n.history.State() })
	if _, err := n.actions.SendEmoji(ctx, "text", "✓", state.PrivacyEpoch, false); err != nil {
		return fmt.Errorf("emoji: %w", err)
	}
	const sample = "DezirClip history round trip"
	row := func() protocol.DesktopEntry {
		for i := 0; i < n.history.Count(); i++ {
			entry := n.history.Row(i)
			if entry.Preview == sample {
				return entry
			}
		}
		return protocol.DesktopEntry{}
	}
	if err := wait("history card action started", func() bool {
		entry := row()
		if entry.Id == 0 || n.mutating || n.history.Reading() {
			return false
		}
		n.actions.target.Invalidate()
		n.rowAction(entry, n.history.Generation(), history.Paste)
		return n.mutating
	}); err != nil {
		return err
	}
	if err := wait("history card copy fallback without Accessibility", func() bool { return !n.mutating && n.notice == n.text("mac_manual_paste") }); err != nil {
		return err
	}
	got, err := exec.CommandContext(ctx, "/usr/bin/pbpaste").Output()
	if err != nil || string(got) != sample {
		return fmt.Errorf("wrong clipboard after card selection: %v", err)
	}
	var ticket pinPreviewRequest
	if err := wait("hover preview", func() bool {
		entry := row()
		if entry.Id == 0 {
			return false
		}
		if n.preview.window == nil || !n.preview.window.IsVisible() {
			n.showPreviewForVerification(entry)
			return false
		}
		ticket = pinPreviewRequest{Params: protocol.DesktopEntryParams{Id: entry.Id, ServiceInstanceId: state.ServiceInstanceId, ExpectedEpoch: state.PrivacyEpoch}, Appearance: n.previewAppearance(), Bounds: n.preview.window.Bounds()}
		return ticket.Bounds.Width > 0 && ticket.Bounds.Height > 0
	}); err != nil {
		return err
	}
	if err := n.shell.resident.send(ctx, residentRequest{Operation: "pin-preview", Preview: &ticket}, 5*time.Second); err != nil {
		return err
	}
	mygo.RunOnMain(func() { n.closePreview() })
	if err := wait("pinned preview body after hover closed", func() bool {
		for p := range pinnedWindows {
			if p.window.IsVisible() && p.body != nil && p.ticket.Params.Id == ticket.Params.Id {
				return true
			}
		}
		return false
	}); err != nil {
		return err
	}
	mygo.RunOnMain(func() {
		for p := range pinnedWindows {
			p.window.Close()
		}
	})
	host, err := n.library.owner.DesktopConnection(ctx)
	if err != nil {
		return err
	}
	defer host.Close()
	selection, err := host.BeginQuickPaste(ctx, host.Hello().State)
	if err != nil {
		return fmt.Errorf("begin quick paste: %w", err)
	}
	if err := host.DismissQuickPaste(ctx, selection, false); err != nil {
		return err
	}
	if err := n.shell.ShowQuickPaste(ctx); err != nil {
		return err
	}
	if err := wait("quick paste panel", func() bool {
		for _, w := range mygo.Windows() {
			if w.Title() == "DezirClip 快速粘贴" && w.IsVisible() {
				return true
			}
		}
		return false
	}); err != nil {
		return err
	}
	return n.shell.ShowQuickPaste(ctx)
}

func (n *nativeMain) showPreviewForVerification(entry protocol.DesktopEntry) {
	n.hoverPreview(entry, n.history.Generation(), ui.Rect{X: 8, Y: 64, W: 280, H: 60})
}
