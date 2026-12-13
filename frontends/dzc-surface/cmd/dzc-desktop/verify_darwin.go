package main

import (
	"context"
	"fmt"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/internal/desktop/application"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/dezirclip/clients/go/client"
	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/history"
)

func hostedVerification() bool {
	return os.Getenv("GITHUB_ACTIONS") == "true" && os.Getenv("RUNNER_ENVIRONMENT") == "github-hosted"
}

// Exercise the signed bundle on a disposable runner with the isolated profile
// seeded by verifyDarwinHistory. No Accessibility or screen recording grant.
func verifyDarwinWindow(n *nativeMain) error {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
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
	if err := wait("initial history session", func() bool {
		state = n.history.State()
		return state.ServiceInstanceId != "" && state.ServiceInstanceId == n.library.owner.Hello().State.ServiceInstanceId && n.history.Count() > 0 && !n.history.Reading()
	}); err != nil {
		return err
	}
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
		var ok bool
		ticket, ok = n.preview.pinRequest(n.previewAppearance())
		return ok && ticket.Params.Id == entry.Id
	}); err != nil {
		return err
	}
	if err := n.preview.resident.send(ctx, residentRequest{Operation: "pin-preview", Preview: &ticket}, 5*time.Second); err != nil {
		return fmt.Errorf("pin signed sample (persisted=%t, same owner=%t): %w", ticket.Params.Id > 0, ticket.Params.ServiceInstanceId == state.ServiceInstanceId, err)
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
	if err := n.shell.ShowQuickPaste(ctx); err != nil {
		return err
	}
	if path := os.Getenv("DZC_TEST_SCREENSHOT"); path != "" {
		if err := verifyDarwinImage(ctx, n, state, path); err != nil {
			return err
		}
	}
	for _, locale := range []string{"zh", "tw", "en", "system"} {
		if err := n.library.SetSetting(ctx, "app.language", locale, state.PrivacyEpoch); err != nil {
			return fmt.Errorf("language save: %w", err)
		}
		settings, err := n.library.reader().CurrentPreferenceValues(ctx)
		if err != nil || settings["app.language"] != locale {
			return fmt.Errorf("language readback %s: %v", locale, err)
		}
	}
	fmt.Println("verified language preferences through new desktop connections")
	for _, action := range []string{"installed-apps", "default-apps"} {
		raw, err := client.PackageTool(ctx, action)
		if err != nil || len(raw) <= 2 {
			return fmt.Errorf("Launch Services %s: %v", action, err)
		}
	}
	fmt.Println("verified installed and default apps through signed helper")
	return nil
}

func (n *nativeMain) showPreviewForVerification(entry protocol.DesktopEntry) {
	n.hoverPreview(entry, n.history.Generation(), ui.Rect{X: 8, Y: 64, W: 280, H: 60})
}

func verifyDarwinImage(ctx context.Context, n *nativeMain, state protocol.RuntimeState, path string) error {
	// OCR on stored images uses the original capture ticket. Enable history
	// only in the disposable test profile, after testing in-memory previews.
	if err := n.library.SetSetting(ctx, "app.persistent", "true", state.PrivacyEpoch); err != nil {
		return fmt.Errorf("enable persistent history: %w", err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	scope := protocol.LibraryStateParams{ServiceInstanceId: state.ServiceInstanceId, ExpectedEpoch: state.PrivacyEpoch}
	owner := n.library.owner
	engine, err := application.OcrEngine(ctx, owner)
	if err != nil || !engine.Available || engine.EngineName != "Apple Vision" {
		return fmt.Errorf("OCR engine discovery: %v", err)
	}
	stale := scope
	stale.ExpectedEpoch++
	if application.CopyCapturedPNG(ctx, owner, stale, data) == nil {
		return fmt.Errorf("stale capture authority accepted")
	}
	if err := application.CopyCapturedPNG(ctx, owner, scope, data); err != nil {
		return fmt.Errorf("screenshot delivery: %w", err)
	}
	fmt.Println("verified generated PNG and rejection after privacy change")
	var row int64
	for ctx.Err() == nil {
		mygo.RunOnMain(func() {
			for i := 0; i < n.history.Count(); i++ {
				entry := n.history.Row(i)
				if entry.ContentType == "image" && entry.SourceApp == "DezirClip Screenshot" {
					row = entry.Id
					break
				}
			}
		})
		if row != 0 {
			break
		}
		time.Sleep(80 * time.Millisecond)
	}
	if row == 0 {
		return fmt.Errorf("generated screenshot missing from history")
	}
	params := protocol.ManualOcrParams{ServiceInstanceId: scope.ServiceInstanceId, ExpectedEpoch: scope.ExpectedEpoch, Id: row}
	for _, manual := range []bool{false, true} {
		for {
			text, err := n.library.reader().OcrText(ctx, manual, params)
			if err != nil {
				return fmt.Errorf("OCR manual=%v: %w", manual, err)
			}
			if !manual && (text.Status == "pending" || text.Status == "processing") && ctx.Err() == nil {
				time.Sleep(100 * time.Millisecond)
				continue
			}
			if text.Status != "done" || text.Text == nil || !strings.Contains(strings.ToUpper(*text.Text), "VISION") {
				return fmt.Errorf("expected recognized image text manual=%v status=%s", manual, text.Status)
			}
			break
		}
	}
	fmt.Println("verified automatic and manual Apple Vision OCR")
	icon, err := n.library.reader().SourceIcon(ctx, protocol.DesktopEntryParams{Id: row, ServiceInstanceId: scope.ServiceInstanceId, ExpectedEpoch: scope.ExpectedEpoch})
	if err != nil || icon == nil || !strings.HasPrefix(*icon, "data:image/png;base64,") {
		return fmt.Errorf("screenshot source icon: %v", err)
	}
	if err := application.DropFiles(ctx, owner, protocol.FileDropParams{ServiceInstanceId: scope.ServiceInstanceId, ExpectedEpoch: scope.ExpectedEpoch, Paths: []string{path}}); err != nil {
		return fmt.Errorf("file drop: %w", err)
	}
	paramsDrag := protocol.FileDragParams{Id: row, ServiceInstanceId: scope.ServiceInstanceId, ExpectedEpoch: scope.ExpectedEpoch}
	paths, err := application.DragFilePaths(ctx, owner, paramsDrag)
	if err != nil || len(paths) != 1 || paths[0] == path {
		return fmt.Errorf("prepare file drag: %v", err)
	}
	info, err := os.Stat(paths[0])
	if err != nil || info.Size() == 0 || info.Mode().Perm()&0077 != 0 {
		return fmt.Errorf("invalid attachment lease: %v", err)
	}
	if _, err := n.library.SetPrivacy(ctx, protocol.PrivacySetParams{Active: true}); err != nil {
		return fmt.Errorf("enter privacy: %w", err)
	}
	if _, err := os.Stat(paths[0]); !os.IsNotExist(err) {
		return fmt.Errorf("old attachment remains readable after privacy change")
	}
	if _, err := application.DragFilePaths(ctx, owner, paramsDrag); err == nil {
		return fmt.Errorf("stale file grant survived epoch change")
	}
	if _, err := os.Stat(path); err != nil {
		return fmt.Errorf("original file lost: %w", err)
	}
	if _, err := n.library.SetPrivacy(ctx, protocol.PrivacySetParams{}); err != nil {
		return fmt.Errorf("leave privacy: %w", err)
	}
	fmt.Println("verified source icon, file drop and drag export revocation")
	return nil
}
