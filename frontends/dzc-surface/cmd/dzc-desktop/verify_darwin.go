package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"github.com/MoeForge/moego/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/ebitengine/purego/objc"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/dezirclip/clients/go/client"
	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/history"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/qrpreview"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/internal/buildinfo"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/internal/desktop/application"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/internal/desktop/platform"
)

func hostedVerification() bool {
	return os.Getenv("GITHUB_ACTIONS") == "true" && os.Getenv("RUNNER_ENVIRONMENT") == "github-hosted"
}

// Exercise the signed bundle on a disposable runner with the isolated profile
// seeded by verifyDarwinHistory. Never request an Accessibility or screen grant.
func verifyDarwinWindow(n *nativeMain, desktop *darwinDesktop) error {
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	wait := func(label string, ready func() bool) error {
		deadline := time.Now().Add(12 * time.Second)
		for ctx.Err() == nil && time.Now().Before(deadline) {
			ok := false
			mygo.RunOnMain(func() { ok = ready() })
			if ok {
				fmt.Println("verified", label)
				return nil
			}
			time.Sleep(50 * time.Millisecond)
		}
		var diagnostic string
		mygo.RunOnMain(func() {
			diagnostic = fmt.Sprintf("visible=%t resume=%d pending=%d reading=%t failed=%t count=%d session=%t background=%t", n.window.IsVisible(), n.resume, n.shell.lifecycle.PendingResume(), n.history.Reading(), n.history.Failed(), n.history.Count(), n.session != nil, n.background.pending != nil)
			diagnostic += fmt.Sprintf(" authorized=%t", n.history.State().ServiceInstanceId != "")
			diagnostic += fmt.Sprintf(" active=%t focused=%t bulk=%t focusPending=%t revealFailed=%t",
				mygo.App.IsActive(), n.window.IsFocused(), n.disclosure.HasBatch(), n.pendingDisclosure != nil, n.notice == n.text("privacy_action_failed"))
		})
		return fmt.Errorf("timeout checking %s (%s)", label, diagnostic)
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
	canPaste, err := n.canAutoPaste(ctx)
	if err != nil {
		return fmt.Errorf("platform capability report: %w", err)
	}
	methods, err := n.library.pasteMethods(ctx)
	access := macPasteState{afterUpdate: true}
	access.observe(methods, err)
	if access.access == macPasteUnavailable || canPaste != (access.access != macPasteDenied) {
		return fmt.Errorf("inconsistent helper access reports: canPaste=%t methods=%v error=%v", canPaste, methods, err)
	}
	fmt.Println("verified helper keystroke and Accessibility probes, can paste:", canPaste)
	// Change the pasteboard through the authenticated helper so that this
	// write cannot race a second capture and retire the card under test.
	var state protocol.RuntimeState
	if err := wait("initial history session", func() bool {
		state = n.history.State()
		return state.ServiceInstanceId != "" && state.ServiceInstanceId == n.library.owner.Hello().State.ServiceInstanceId && n.history.Count() > 0 && !n.history.Reading()
	}); err != nil {
		return err
	}
	if err := wait("update launch checked paste access before any settings interaction", func() bool {
		return !n.macPaste.afterUpdate && n.macPaste.access == access.access && n.macPaste.warning == access.warning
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
	mygo.RunOnMain(func() {
		n.setClipboardQuery(sample)
		n.editQuery(false)
	})
	var selected int64
	var capturedSource string
	if err := wait("visible history card", func() bool {
		entry := row()
		if entry.Id == 0 || n.history.Count() != 1 || n.mutating || n.history.Reading() || n.list.List == nil {
			return false
		}
		selected = entry.Id
		capturedSource = entry.SourceApp
		return n.list.List.Bounds().H > 25 && n.list.List.ContentHeight() > 10
	}); err != nil {
		return err
	}
	if capturedSource != "" {
		return fmt.Errorf("attributed a pasteboard capture to an unverified application")
	}
	// Select a real, disposable editor after the history is already visible.
	// The editor only records changes to its own document, never key events.
	pid, err := strconv.Atoi(os.Getenv("DZC_TEST_EDITOR_PID"))
	if err != nil || pid < 2 {
		return fmt.Errorf("missing hosted AppKit editor")
	}
	editor := func() objc.ID {
		return objc.ID(objc.GetClass("NSRunningApplication")).Send(
			objc.RegisterName("runningApplicationWithProcessIdentifier:"), int32(pid))
	}
	activateEditor := func() bool {
		target := editor()
		if target != 0 && objc.Send[bool](target, objc.RegisterName("isActive")) && !n.window.IsFocused() {
			return true
		}
		if n.window.IsFocused() {
			platform.ReleasePanelKey(n.window)
		}
		if target != 0 {
			target.Send(objc.RegisterName("activateWithOptions:"), uintptr(0))
		}
		return false
	}
	if err := wait("external AppKit editor active after showing history", activateEditor); err != nil {
		return err
	}
	// Dispatch only once, through the non-activating panel's AppKit content.
	// A controller call alone would not catch hit-testing or gesture failures.
	var clickErr error
	mygo.RunOnMain(func() {
		if target := editor(); target == 0 || !objc.Send[bool](target, objc.RegisterName("isActive")) || !n.window.IsVisible() || n.window.IsFocused() {
			clickErr = fmt.Errorf("editor lost focus before the click, history visible=%v focused=%v", n.window.IsVisible(), n.window.IsFocused())
			return
		}
		clickErr = clickFirstHistoryCard(n)
		if clickErr == nil && n.window.IsFocused() {
			clickErr = fmt.Errorf("passive history click stole keyboard focus")
		}
	})
	if clickErr != nil {
		return clickErr
	}
	var completed, dialog, visible bool
	editorResult := os.Getenv("DZC_TEST_EDITOR_OUTPUT")
	received := func() bool {
		value, err := os.ReadFile(editorResult)
		return err == nil && string(value) == sample
	}
	deadline := time.Now().Add(7 * time.Second)
	for time.Now().Before(deadline) && ctx.Err() == nil {
		mygo.RunOnMain(func() {
			dialog, visible = n.hasHistoryDialog(), n.window.IsVisible()
			completed = !n.mutating && n.notice == n.text("mac_manual_paste")
		})
		if dialog || completed || received() {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	got, err := exec.CommandContext(ctx, "/usr/bin/pbpaste").Output()
	if err != nil || string(got) != sample || dialog || canPaste && !received() || !canPaste && (!completed || received()) {
		return fmt.Errorf("card click: visible=%t dialog=%t clipboard=%t fallback=%t editor=%t, read=%v", visible, dialog, string(got) == sample, completed, received(), err)
	}
	fmt.Println("verified history card action, pasted into AppKit editor:", received(), "manual copy:", completed)
	if canPaste {
		if err := wait("hide after automatic paste", func() bool { return !n.window.IsVisible() }); err != nil {
			return err
		}
		mygo.RunOnMain(desktop.actions[mainShortcutSetting])
		if err := wait("reopen after paste", func() bool {
			return n.window.IsVisible() && n.resume == 0 && !n.history.Reading() && row().Id != 0
		}); err != nil {
			return err
		}
		mygo.RunOnMain(func() {
			n.actions.target.Invalidate()
			n.rowAction(row(), n.history.Generation(), history.Paste)
		})
		if err := wait("manual copy when no target remains", func() bool {
			return !n.mutating && n.notice == n.text("mac_manual_paste")
		}); err != nil {
			return err
		}
	}
	if err := n.library.SetSetting(ctx, "app.theme", "liquid-glass", state.PrivacyEpoch); err != nil {
		return fmt.Errorf("Liquid Glass setting: %w", err)
	}
	if err := wait("Liquid Glass material on history", func() bool {
		return n.themeBase() == "liquid-glass" && desktop.pinned.frame.Kind == "liquid-glass" && hasGlassMaterial(n.window)
	}); err != nil {
		return err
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
		return ok && ticket.Params.Id == entry.Id && hasGlassMaterial(n.preview.window)
	}); err != nil {
		return err
	}
	if err := verifyOpacityDrag("hover", wait, func() *previewOpacityControl { return n.preview.opacity }); err != nil {
		return err
	}
	if err := n.preview.resident.send(ctx, residentRequest{Operation: "pin-preview", Preview: &ticket}, 5*time.Second); err != nil {
		return fmt.Errorf("pin signed sample (persisted=%t, same owner=%t): %w", ticket.Params.Id > 0, ticket.Params.ServiceInstanceId == state.ServiceInstanceId, err)
	}
	mygo.RunOnMain(func() { n.closePreview() })
	var pinned *pinnedPreview
	if err := wait("pinned preview body after hover closed", func() bool {
		for p := range pinnedWindows {
			if p.window.IsVisible() && p.body != nil && p.ticket.Params.Id == ticket.Params.Id && hasGlassMaterial(p.window) {
				pinned = p
				return true
			}
		}
		return false
	}); err != nil {
		return err
	}
	if err := verifyOpacityDrag("pinned", wait, func() *previewOpacityControl { return &pinned.opacity }); err != nil {
		return err
	}
	if err := n.library.SetSetting(ctx, "app.language", "tw", state.PrivacyEpoch); err != nil {
		return err
	}
	if err := wait("live language change on pinned preview", func() bool {
		for p := range pinnedWindows {
			if p.ticket.Params.Id == ticket.Params.Id && p.window.IsVisible() && p.window.Title() == "DezirClip 固定預覽" &&
				p.ticket.Appearance.Language == "tw" && p.ticket.Appearance.Close == mainLanguage("tw").text("preview_toolbar_close") {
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
	mygo.RunOnMain(func() {
		n.setClipboardQuery("")
		n.editQuery(false)
	})
	if err := wait("unfiltered history after card click", func() bool {
		return n.history.Count() > 0 && !n.history.Reading() && n.history.Filter().Query == ""
	}); err != nil {
		return err
	}
	if err := wait("editor active before quick paste", activateEditor); err != nil {
		return err
	}
	selection, err = host.BeginQuickPaste(ctx, selection.State)
	if err != nil {
		return err
	}
	if manual := selection.ManualCopy != nil && *selection.ManualCopy; manual == canPaste {
		return fmt.Errorf("quick paste ticket did not reflect the active editor and paste permissions")
	}
	if err := host.PasteQuickSelection(ctx, selection, selection.State, selected); err != nil {
		return fmt.Errorf("quick selection: %w", err)
	}
	if err := host.PasteQuickSelection(ctx, selection, selection.State, selected); err == nil {
		return fmt.Errorf("quick selection reused a consumed ticket")
	}
	fmt.Println("verified quick selection and rejection of a reused ticket")
	if canPaste {
		if err := wait("quick selection delivered once to the AppKit editor", func() bool {
			value, err := os.ReadFile(editorResult)
			return err == nil && string(value) == sample+sample
		}); err != nil {
			return err
		}
	}
	if err := verifyQuickLayouts(ctx, desktop, state.PrivacyEpoch, canPaste, editorResult, wait); err != nil {
		return err
	}
	if canPaste {
		if err := verifyDarwinPanelPaste(n, sample, editorResult, activateEditor, wait); err != nil {
			return err
		}
	}
	// A successful paste clears the search, asynchronously replacing the
	// filtered page. Wait for the menu's actual source before clicking once.
	if err := wait("QR source visible after clearing the search", func() bool {
		return n.history.Filter().Query == "" && !n.history.Reading() && !n.mutating && row().Id != 0
	}); err != nil {
		return err
	}
	if err := verifyDarwinQR(ctx, n, state, row, sample, wait); err != nil {
		return err
	}
	if err := verifyDarwinClipboardQR(ctx, n, "中文短文本 👋", false, wait); err != nil {
		return err
	}
	if err := verifyDarwinClipboardQR(ctx, n, strings.Repeat("ABC 12", 716), false, wait); err != nil {
		return err
	}
	if path := os.Getenv("DZC_TEST_SCREENSHOT"); path != "" {
		if err := verifyDarwinImage(ctx, n, desktop, state, path); err != nil {
			return err
		}
		if err := verifyDarwinClipboardQR(ctx, n, "https://example.test/Mac?q=中文", true, wait); err != nil {
			return err
		}
	}
	// The export test intentionally changed the privacy epoch. Subsequent
	// preferences are new actions and must use the refreshed authority.
	current, err := n.library.Status(ctx)
	if err != nil {
		return err
	}
	state = current.State
	if err := verifyDarwinQueue(ctx, n, state); err != nil {
		return err
	}
	current, err = n.library.Status(ctx)
	if err != nil {
		return err
	}
	state = current.State
	if err := verifyDarwinTagDisclosure(ctx, n, state, wait, activateEditor); err != nil {
		return err
	}
	if err := verifyDarwinCaptureRecovery(ctx, n, state, wait); err != nil {
		return err
	}
	current, err = n.library.Status(ctx)
	if err != nil {
		return err
	}
	state = current.State
	for _, action := range []string{"installed-apps", "default-apps"} {
		raw, err := client.PackageTool(ctx, action)
		if err != nil || len(raw) <= 2 {
			return fmt.Errorf("Launch Services %s: %v", action, err)
		}
	}
	fmt.Println("verified installed and default apps through signed helper")
	var main, mono string
	mygo.RunOnMain(func() {
		main = n.fontChoices.main[0]
		mono = n.fontChoices.mono[0]
	})
	for key, font := range map[string]string{protocol.SettingFontMain: main, protocol.SettingFontMono: mono} {
		if err := n.library.SetSetting(ctx, key, font, state.PrivacyEpoch); err != nil {
			return fmt.Errorf("save %s: %w", key, err)
		}
		if err := wait("applied "+key, func() bool { return n.preferences[key] == font }); err != nil {
			return err
		}
	}
	if err := verifyMenuBar(ctx, desktop, state, wait); err != nil {
		return err
	}
	for _, id := range []string{"general", "clipboard", "appearance", "applications", "data", "tools", "privacy", "about"} {
		mygo.RunOnMain(func() {
			if n.settingsWide {
				n.settingsSection = id
				n.settingsUI.section.Set(id)
				n.retireInactiveSettings()
			} else {
				for key, value := range n.settingsOpen {
					value.Set(key == id)
				}
			}
		})
		if err := wait("settings "+id, func() bool {
			return n.settingsUI != nil && n.settingsSection == id && n.settingsPaneVisible(id)
		}); err != nil {
			return err
		}
		if id == "clipboard" {
			if err := wait("paste options and permission status match the active macOS Host", func() bool {
				return strings.Contains(n.pasteOptions, "cmd") && n.macPaste.access == access.access
			}); err != nil {
				return err
			}
			for _, method := range []string{"keyboard:15;com.apple.TextEdit=direct", "auto"} {
				if err := n.library.SetSetting(ctx, nativePasteMethodKey, method, state.PrivacyEpoch); err != nil {
					return err
				}
				if err := wait("persist paste method "+method, func() bool { return n.preferences[nativePasteMethodKey] == method }); err != nil {
					return err
				}
			}
		}
		if id == "tools" {
			// Escape from the region selector must leave Settings visible.
			if err := verifyDarwinScreenshot(ctx, desktop, n, state, false, nil); err != nil {
				return err
			}
		}
		// Let AppKit paint each mounted form and process its deferred probes.
		time.Sleep(180 * time.Millisecond)
	}
	mygo.RunOnMain(n.viewAction(n.closeSettings))
	if err := wait("settings returns to history", func() bool {
		return !n.showSettings && n.settingsUI == nil && n.list.List != nil && n.history.Count() > 0
	}); err != nil {
		return err
	}
	for _, pref := range [][2]string{{"app.idle_destroy_seconds", "5"}, {"app.idle_destroy_enabled", "true"}} {
		if err := n.library.SetSetting(ctx, pref[0], pref[1], state.PrivacyEpoch); err != nil {
			return err
		}
	}
	if err := wait("idle destruction enabled", func() bool {
		return n.preferences["app.idle_destroy_enabled"] == "true" && n.preferences["app.idle_destroy_seconds"] == "5"
	}); err != nil {
		return err
	}
	mygo.RunOnMain(desktop.actions[mainShortcutSetting])
	if err := wait("idle destroys history without quitting", func() bool { return n.window.IsDestroyed() && desktop.nativeMain == nil && desktop.tray != nil }); err != nil {
		return err
	}
	if err := verifyDarwinScreenshot(ctx, desktop, nil, state, false, nil); err != nil {
		return err
	}
	mygo.RunOnMain(desktop.actions[mainShortcutSetting])
	return wait("shortcut creates a fresh window on the same Host", func() bool {
		return desktop.nativeMain != nil && desktop.nativeMain != n && desktop.window.IsVisible() && desktop.history.State().ServiceInstanceId == state.ServiceInstanceId && desktop.history.Count() > 0 && desktop.resume == 0
	})
}

func verifyDarwinCaptureRecovery(ctx context.Context, n *nativeMain, state protocol.RuntimeState, wait func(string, func() bool) error) error {
	empty, excluded := "", "Synthetic legacy exclusion"
	request := protocol.CaptureSettingParams{ServiceInstanceId: state.ServiceInstanceId, ExpectedEpoch: state.PrivacyEpoch,
		Key: sourceExclusionsSetting, ExpectedValue: &empty, Value: excluded}
	if err := n.library.SavePrivacyText(ctx, request); err != nil {
		return fmt.Errorf("seed a legacy capture exclusion: %w", err)
	}
	if err := wait("legacy exclusion pauses recording without an editable source field", func() bool {
		return n.sourceCapturePaused() && n.preferences[sourceExclusionsSetting] == excluded && n.history.State().PrivacyEpoch > state.PrivacyEpoch
	}); err != nil {
		return err
	}
	const sample = "Synthetic Mac copy during capture pause"
	copy := exec.CommandContext(ctx, "/usr/bin/pbcopy")
	copy.Stdin = strings.NewReader(sample)
	if err := copy.Run(); err != nil {
		return err
	}
	mygo.RunOnMain(n.viewAction(func() {
		request.ExpectedEpoch = n.history.State().PrivacyEpoch
		request.Value, request.ExpectedValue = "", &excluded
		n.resumeMacCapture(request)
	}))
	if err := wait("confirmed recovery clears only the old list", func() bool {
		return n.history.State().PrivacyEpoch > request.ExpectedEpoch && !n.sourceCapturePaused() && n.preferences[sourceExclusionsSetting] == ""
	}); err != nil {
		return err
	}
	history := &History{actions: n.library.owner}
	if page, err := history.List(ctx, sample, 0); err != nil || len(page.Rows) != 0 {
		return fmt.Errorf("copy during the capture pause was not excluded: %v", err)
	}
	return nil
}

func verifyDarwinTagDisclosure(ctx context.Context, n *nativeMain, state protocol.RuntimeState, wait func(string, func() bool) error, activateEditor func() bool) error {
	const tag = "macOS reveal check"
	const text = "Synthetic protected tag entry"
	id, err := n.library.AddManual(ctx, text, protocol.ManualEntryParams{
		ContentType: "text", Tags: []string{tag, "sensitive"},
		ServiceInstanceId: state.ServiceInstanceId, ExpectedEpoch: state.PrivacyEpoch,
	})
	if err != nil {
		return fmt.Errorf("seed protected tag entry: %w", err)
	}
	if err := wait("protected entry in history", func() bool {
		return n.session != nil && !n.history.Reading() && n.history.Count() > 0 && n.history.IDAt(0) == id
	}); err != nil {
		return err
	}
	mygo.RunOnMain(n.viewAction(func() {
		n.openTagLibrary()
		if n.tagLibrary != nil {
			n.chooseLibraryTag(n.tagLibrary, tag)
		}
	}))
	var row protocol.DesktopEntry
	if err := wait("masked row and enabled tag reveal action", func() bool {
		tags := n.tagLibrary
		if tags == nil || tags.view == nil || !tags.view.actions.Peek().canReveal || n.history.Count() != 1 || n.history.IDAt(0) != id {
			return false
		}
		row = n.history.Row(0)
		return nativeConcealed(row) && n.protectedBody(row) == nil && n.presentation.rows[id] != nil
	}); err != nil {
		return err
	}
	if err := wait("external editor active before tag reveal", activateEditor); err != nil {
		return err
	}
	mygo.RunOnMain(func() {
		bounds := n.tagLibrary.view.reveal.Bounds()
		if bounds.W <= 0 || bounds.H <= 0 || n.window.IsFocused() {
			err = fmt.Errorf("tag reveal button absent or history unexpectedly active")
			return
		}
		_, height := n.window.ContentSize()
		point := appKitPoint{float64(bounds.X + bounds.W/2), float64(height) - float64(bounds.Y+bounds.H/2)}
		err = appKitClick(objc.ID(n.window.NativeHandle()), point, 1, 0, false)
	})
	if err != nil {
		return err
	}
	if err := wait("tag reveal focuses passive panel and reads protected body", func() bool {
		body := n.protectedBody(row)
		return mygo.App.IsActive() && n.window.IsFocused() && n.disclosure.HasBatch() && body != nil && body.summary == text
	}); err != nil {
		return err
	}
	if err := wait("tag reveal revoked on return to editor", func() bool {
		return activateEditor() && !n.disclosure.HasBatch() && n.protectedBody(row) == nil
	}); err != nil {
		return err
	}
	mygo.RunOnMain(n.viewAction(n.closeTagLibrary))
	return wait("unfiltered history after tag reveal", func() bool {
		return n.tagLibrary == nil && !n.history.Reading() && n.history.Count() > 1
	})
}

// Exercise both kinds of AppKit focus without reactivating the editor
// from the test after a click.
func verifyDarwinPanelPaste(n *nativeMain, sample, output string, activateEditor func() bool, wait func(string, func() bool) error) error {
	previous, err := os.ReadFile(output)
	if err != nil {
		return err
	}
	var pinned bool
	mygo.RunOnMain(func() {
		pinned = n.pinned
		n.pinned = true
	})
	defer mygo.RunOnMain(func() { n.pinned = pinned })
	for i, activate := range []bool{false, true} {
		if err := wait("editor active before searching", activateEditor); err != nil {
			return err
		}
		mygo.RunOnMain(func() {
			n.focusForInteraction()
			n.setClipboardQuery(sample)
			n.editQuery(false)
		})
		if err := wait("search took keyboard focus with a bound destination", func() bool {
			return n.window.IsFocused() && !n.actions.target.NeedsCapture() && !n.history.Reading() &&
				n.history.Count() == 1 && n.history.Row(0).Preview == sample && n.list.List != nil && n.list.List.ContentHeight() > 10
		}); err != nil {
			return err
		}
		if activate {
			mygo.RunOnMain(func() { mygo.App.Focus() })
			if err := wait("DezirClip is the frontmost app before pasting", func() bool {
				return mygo.App.IsActive() && n.window.IsFocused()
			}); err != nil {
				return err
			}
		}
		var clickErr error
		mygo.RunOnMain(func() { clickErr = clickFirstHistoryCard(n) })
		if clickErr != nil {
			return clickErr
		}
		label := fmt.Sprintf("single paste back to the original editor after search (app activated=%t)", activate)
		if err := wait(label, func() bool {
			if n.mutating || n.window.IsFocused() || !n.window.IsVisible() || mygo.App.IsActive() {
				return false
			}
			value, err := os.ReadFile(output)
			return err == nil && string(value) == string(previous)+strings.Repeat(sample, 1+i)
		}); err != nil {
			return err
		}
	}
	return nil
}

func verifyDarwinClipboardQR(ctx context.Context, n *nativeMain, sample string, persistent bool, wait func(string, func() bool) error) error {
	cmd := exec.CommandContext(ctx, "/usr/bin/pbcopy")
	cmd.Env = append(os.Environ(), "LC_ALL=en_US.UTF-8")
	cmd.Stdin = strings.NewReader(sample)
	if err := cmd.Run(); err != nil {
		return err
	}
	chars := []rune(sample)
	prefix := string(chars[:min(20, len(chars))])
	row := func() protocol.DesktopEntry {
		for i := 0; i < n.history.Count(); i++ {
			entry := n.history.Row(i)
			if entry.Id != 0 && (entry.Id > 0) == persistent && strings.HasPrefix(entry.Preview, prefix) {
				return entry
			}
		}
		return protocol.DesktopEntry{}
	}
	var state protocol.RuntimeState
	if err := wait(fmt.Sprintf("captured QR source (bytes=%d persistent=%t)", len(sample), persistent), func() bool {
		state = n.history.State()
		return !n.mutating && !n.history.Reading() && row().Id != 0
	}); err != nil {
		return err
	}
	return verifyDarwinQR(ctx, n, state, row, sample, wait)
}

// Use the actual history menu, including the default in-memory entry path.
// Only the synthetic fixture is checked. Never log an entry or its QR image.
func verifyDarwinQR(ctx context.Context, n *nativeMain, state protocol.RuntimeState, row func() protocol.DesktopEntry, sample string, wait func(string, func() bool) error) error {
	var id int64
	var opened bool
	mygo.RunOnMain(func() {
		entry := row()
		id = entry.Id
		for _, action := range n.entryMenuActions(entry, n.history.Generation(), ui.Rect{}) {
			if action.Label == n.text("native_qr_code") && !action.Disabled {
				action.Run()
				opened = n.qr != nil
				return
			}
		}
	})
	if !opened {
		return fmt.Errorf("QR menu did not open (entry found=%t)", id != 0)
	}
	defer mygo.RunOnMain(n.viewAction(n.closeQR))
	var ready bool
	summary := sample
	if chars := []rune(sample); len(chars) > 60 {
		summary = string(chars[:60]) + "…"
	}
	digest := fmt.Sprintf("%x", sha256.Sum256([]byte(sample)))
	if err := wait("QR dialog finished reading the authorized entry", func() bool {
		if n.qr == nil {
			return true
		}
		if n.qr.Controller.State().Loading {
			return false
		}
		preview := n.qr.Controller.State().Preview
		ready = n.qr.Controller.CanCopy() && preview.Summary == summary && preview.ContentSha256 == digest &&
			strings.HasPrefix(preview.Image, "data:image/png;base64,iVBOR")
		return true
	}); err != nil {
		return err
	}
	if !ready {
		preview, err := n.library.reader().HistoryQR(ctx, protocol.DesktopEntryParams{
			Id: id, ServiceInstanceId: state.ServiceInstanceId, ExpectedEpoch: state.PrivacyEpoch,
		})
		return fmt.Errorf("QR preview failed (session entry=%t, image=%t, summary matches=%t, read=%v)", id < 0, preview.Image != "", preview.Summary == summary, err)
	}
	if len(sample) == 4296 {
		if err := verifyDarwinQRZoom(n, wait); err != nil {
			return err
		}
	}
	mygo.RunOnMain(func() { n.copyQR(n.qr) })
	if err := wait("QR preview copied as SVG", func() bool {
		return n.qr != nil && !n.mutating && n.qr.Controller.State().Feedback == qrpreview.Copied
	}); err != nil {
		return err
	}
	svg, err := exec.CommandContext(ctx, "/usr/bin/pbpaste").Output()
	if err != nil || !bytes.Contains(svg, []byte("<svg")) || !bytes.Contains(svg, []byte("</svg>")) {
		return fmt.Errorf("QR SVG missing from the pasteboard: %v", err)
	}
	return nil
}

func verifyDarwinQRZoom(n *nativeMain, wait func(string, func() bool) error) error {
	var before, compact, target mygo.Rectangle
	mygo.RunOnMain(func() {
		before = n.window.ContentBounds()
		n.window.SetContentSize(250, 300)
	})
	defer mygo.RunOnMain(func() { n.window.SetContentBounds(before) })
	// AppKit reports the new frame before MyGo has laid out the new
	// input surface. Click the actual button once it spans that frame.
	buttonReady := func(frame mygo.Rectangle, zoomed bool) bool {
		if n.qr == nil || (n.qr.ZoomGrid() != 0) != zoomed || n.window.ContentBounds() != frame {
			return false
		}
		button := n.qr.GridButtonBounds()
		if zoomed {
			extent := float32(min(frame.Width, frame.Height))
			return button.W >= extent-1 && button.H >= extent-1
		}
		point := button.Center()
		return button.W > 0 && button.H > 0 && point.X > 0 && point.X < float32(frame.Width) &&
			point.Y > 0 && point.Y < float32(frame.Height)
	}
	if err := wait("compact window for dense QR preview", func() bool {
		compact = n.window.ContentBounds()
		display := mygo.Screen.DisplayMatching(compact)
		target = qrZoomArea(compact, display.WorkArea, 185, display.ScaleFactor)
		return compact.Width == 250 && compact.Height == 300 && buttonReady(compact, false)
	}); err != nil {
		return err
	}
	for i, expected := range []mygo.Rectangle{target, compact} {
		var clickErr error
		mygo.RunOnMain(func() {
			if n.qr == nil {
				clickErr = fmt.Errorf("QR dialog disappeared before zoom click")
				return
			}
			center := n.qr.GridButtonBounds().Center()
			_, height := n.window.ContentSize()
			point := appKitPoint{float64(center.X), float64(height) - float64(center.Y)}
			clickErr = appKitClick(objc.ID(n.window.NativeHandle()), point, 1, 0, false)
		})
		if clickErr != nil {
			return clickErr
		}
		if err := wait(fmt.Sprintf("dense QR zoom and bounds (enlarged=%t)", i == 0), func() bool {
			return buttonReady(expected, i == 0)
		}); err != nil {
			mygo.RunOnMain(func() {
				fmt.Printf("QR expected=%+v frame=%+v pending=%+v\n", expected, n.window.ContentBounds(), n.qrZoom)
				if n.qr != nil {
					fmt.Printf("QR grid=%d button=%+v\n", n.qr.ZoomGrid(), n.qr.GridButtonBounds())
				}
			})
			return err
		}
	}
	return nil
}

func verifyQuickLayouts(ctx context.Context, desktop *darwinDesktop, epoch uint64, canPaste bool, output string, wait func(string, func() bool) error) error {
	n := desktop.nativeMain
	panel := func() *mygo.Window {
		for _, w := range mygo.Windows() {
			if w.Title() == "DezirClip "+n.language().trayLabels()[2] && w.IsVisible() {
				return w
			}
		}
		return nil
	}
	for _, layout := range []string{"list", "ring", "single-ring"} {
		if err := n.library.SetSetting(ctx, nativeQuickPasteLayout.Key, layout, epoch); err != nil {
			return fmt.Errorf("save quick layout %s: %w", layout, err)
		}
		if err := n.shell.ShowQuickPaste(ctx); err != nil {
			return err
		}
		if err := wait("passive quick paste "+layout, func() bool {
			window := panel()
			if window == nil || !window.IsPanel() || window.IsFocused() {
				return false
			}
			if layout != "list" {
				return !window.HasShadow() && !hasGlassMaterial(window)
			}
			return hasGlassMaterial(window)
		}); err != nil {
			mygo.RunOnMain(func() {
				for _, w := range mygo.Windows() {
					if w.IsPanel() && !w.IsDestroyed() {
						fmt.Printf("quick paste probe titleMatches=%t visible=%t focused=%t shadow=%t glass=%t\n", w.Title() == "DezirClip "+n.language().trayLabels()[2], w.IsVisible(), w.IsFocused(), w.HasShadow(), hasGlassMaterial(w))
					}
				}
			})
			return err
		}
		if layout == "list" {
			// The search field is the first row below the 12-point inset.
			var clickErr error
			mygo.RunOnMain(func() {
				w := panel()
				if w == nil {
					clickErr = fmt.Errorf("quick paste list closed before search")
					return
				}
				width, height := w.ContentSize()
				clickErr = appKitClick(objc.ID(w.NativeHandle()), appKitPoint{float64(width) / 2, float64(height) - 28}, 1, 0, false)
			})
			if clickErr != nil {
				return clickErr
			}
			if err := wait("quick paste search click takes keyboard focus", func() bool {
				w := panel()
				return w != nil && w.IsFocused() && desktop.panel.FirstResultBounds().H > 0
			}); err != nil {
				return err
			}
			if canPaste {
				previous, err := os.ReadFile(output)
				if err != nil {
					return err
				}
				mygo.RunOnMain(func() {
					w := panel()
					row := desktop.panel.FirstResultBounds()
					if w == nil || !w.IsFocused() || row.H <= 0 {
						clickErr = fmt.Errorf("quick selection unavailable after search")
						return
					}
					if desktop.panel.ManualCopy() {
						clickErr = fmt.Errorf("quick selection unexpectedly requires manual paste with the editor available")
						return
					}
					center := row.Center()
					_, height := w.ContentSize()
					clickErr = appKitClick(objc.ID(w.NativeHandle()), appKitPoint{float64(center.X), float64(height) - float64(center.Y)}, 1, 0, false)
				})
				if clickErr != nil {
					return clickErr
				}
				if err := wait("quick paste after search returned input to the editor", func() bool {
					value, err := os.ReadFile(output)
					return panel() == nil && err == nil && len(value) > len(previous) && bytes.HasPrefix(value, previous)
				}); err != nil {
					mygo.RunOnMain(func() {
						value, readErr := os.ReadFile(output)
						fmt.Printf("quick paste panel visible=%t first=%+v editor readable=%t byte change=%d\n",
							panel() != nil, desktop.panel.FirstResultBounds(), readErr == nil, len(value)-len(previous))
					})
					return err
				}
				pasted, err := exec.CommandContext(ctx, "/usr/bin/pbpaste").Output()
				value, readErr := os.ReadFile(output)
				if err != nil || readErr != nil || !bytes.Equal(value, append(previous, pasted...)) {
					return fmt.Errorf("focused quick paste did not deliver exactly one selected entry")
				}
				fmt.Println("verified one quick paste after search")
				continue
			}
		}
		if err := n.shell.ShowQuickPaste(ctx); err != nil {
			return err
		}
		if err := wait("dismiss quick paste "+layout, func() bool { return panel() == nil }); err != nil {
			return err
		}
	}
	return nil
}

// Verify the AppKit backing material, not just a saved theme identifier.
func hasGlassMaterial(window *mygo.Window) bool {
	class := objc.GetClass("NSGlassEffectView")
	if class == 0 {
		class = objc.GetClass("NSVisualEffectView")
	}
	view := findView(objc.ID(window.NativeHandle()).Send(objc.RegisterName("contentView")), class)
	if view == 0 {
		return false
	}
	if objc.GetClass("NSGlassEffectView") != 0 {
		return objc.Send[int64](view, objc.RegisterName("style")) == 1 && view.Send(objc.RegisterName("tintColor")) != 0
	}
	return true
}

func findView(view objc.ID, class objc.Class) objc.ID {
	if view == 0 || objc.Send[bool](view, objc.RegisterName("isKindOfClass:"), class) {
		return view
	}
	children := view.Send(objc.RegisterName("subviews"))
	for i, count := uintptr(0), uintptr(children.Send(objc.RegisterName("count"))); i < count; i++ {
		if found := findView(children.Send(objc.RegisterName("objectAtIndex:"), i), class); found != 0 {
			return found
		}
	}
	return 0
}

func (n *nativeMain) showPreviewForVerification(entry protocol.DesktopEntry) {
	n.hoverPreview(entry, n.history.Generation(), ui.Rect{X: 8, Y: 64, W: 280, H: 60})
}

// Substitute only the system permission prompt and screencapture. Inspect the
// real AppKit window while the selector is active, before any cleanup can run.
// A nil window models a background shortcut and nil data models Escape.
func verifyDarwinScreenshot(ctx context.Context, desktop *darwinDesktop, n *nativeMain, state protocol.RuntimeState, full bool, data []byte) error {
	r := residentRequest{Instance: state.ServiceInstanceId, Epoch: state.PrivacyEpoch, Full: full}
	dock := &desktop.mainShell.dock
	before := dock.dialogs.Load()
	var opacity float64
	if n != nil {
		mygo.RunOnMain(func() { opacity = n.window.Opacity() })
	}
	unchanged := func() bool {
		ok := false
		mygo.RunOnMain(func() {
			ok = desktop.nativeMain == n && (n == nil || !n.window.IsDestroyed() && n.window.IsVisible() &&
				opacity > 0 && n.window.Opacity() == opacity)
		})
		return ok
	}
	selected := false
	err := desktop.captureScreen(ctx, r, func(context.Context) bool { return true }, func(_ context.Context, gotFull bool) ([]byte, error) {
		if gotFull != full || !desktop.capturing.Load() || dock.dialogs.Load() <= before || !unchanged() {
			return nil, fmt.Errorf("window or docking guard changed during screenshot (full=%t)", full)
		}
		selected = true
		return data, nil
	})
	if err != nil {
		return err
	}
	if !selected || desktop.capturing.Load() || dock.dialogs.Load() != before || !unchanged() {
		return fmt.Errorf("screenshot did not preserve window and release docking guard (full=%t)", full)
	}
	fmt.Printf("verified screenshot window visibility (full=%t, cancelled=%t, idle=%t)\n", full, data == nil, n == nil)
	return nil
}

func verifyDarwinImage(ctx context.Context, n *nativeMain, desktop *darwinDesktop, state protocol.RuntimeState, path string) error {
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
	// Test the default in-memory history first. Only the disposable
	// runner profile enables saving in order to exercise the second path.
	var row int64
	for _, persistent := range []bool{false, true} {
		if persistent {
			if err := n.library.SetSetting(ctx, "app.persistent", "true", state.PrivacyEpoch); err != nil {
				return fmt.Errorf("enable persistent history: %w", err)
			}
		}
		// Exercise both capture modes without recording the runner's screen.
		if err := verifyDarwinScreenshot(ctx, desktop, n, state, persistent, data); err != nil {
			return fmt.Errorf("screenshot delivery: %w", err)
		}
		fmt.Println("verified generated PNG and rejection after privacy change")
		row = 0
		for ctx.Err() == nil {
			mygo.RunOnMain(func() {
				for i := 0; i < n.history.Count(); i++ {
					entry := n.history.Row(i)
					if entry.ContentType == "image" && entry.SourceApp == "DezirClip Screenshot" && (entry.Id > 0) == persistent {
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
		if err := application.CopyOCRText(ctx, owner, params); err != nil {
			return fmt.Errorf("copy recognized text persistent=%t: %w", persistent, err)
		}
		copied, err := exec.CommandContext(ctx, "/usr/bin/pbpaste").Output()
		if err != nil || !strings.Contains(strings.ToUpper(string(copied)), "VISION") {
			return fmt.Errorf("missing recognized text on pasteboard: %v", err)
		}
		fmt.Printf("verified automatic and manual Apple Vision OCR and copying, persistent=%t\n", persistent)
	}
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

func verifyDarwinQueue(ctx context.Context, n *nativeMain, state protocol.RuntimeState) error {
	scope := protocol.LibraryStateParams{ServiceInstanceId: state.ServiceInstanceId, ExpectedEpoch: state.PrivacyEpoch}
	configure := func(value string) error {
		return n.library.ConfigurePasteQueueOwned(ctx, protocol.QueueSettingParams{
			ServiceInstanceId: scope.ServiceInstanceId, ExpectedEpoch: scope.ExpectedEpoch,
			Key: "app.sequential_mode", Value: value,
		})
	}
	if err := configure("true"); err != nil {
		return fmt.Errorf("enable queue: %w", err)
	}
	status, err := n.library.PasteQueueStatusOwned(ctx, scope)
	if err != nil || status.Count != 0 || !status.Preferences.Sequential || status.Preferences.PasteMethod != "auto" {
		return fmt.Errorf("initial queue status: %v", err)
	}
	put := func(text string) error {
		cmd := exec.CommandContext(ctx, "/usr/bin/pbcopy")
		cmd.Stdin = strings.NewReader(text)
		return cmd.Run()
	}
	const private = "DezirClip excluded queue sample"
	const first = "DezirClip first copy after resume"
	// Do not wait for a sampling tick between the resume ACK and pbcopy.
	// The content from privacy mode must be skipped, but this new copy
	// must enter both history and the sequential queue exactly once.
	if _, err := n.library.SetPrivacy(ctx, protocol.PrivacySetParams{Active: true}); err != nil {
		return err
	}
	if err := put(private); err != nil {
		return err
	}
	resumed, err := n.library.SetPrivacy(ctx, protocol.PrivacySetParams{})
	if err != nil {
		return err
	}
	scope.ExpectedEpoch = resumed.State.PrivacyEpoch
	if err := put(first); err != nil {
		return err
	}
	for attempts := 0; attempts < 60 && status.Count == 0; attempts++ {
		time.Sleep(100 * time.Millisecond)
		if status, err = n.library.PasteQueueStatusOwned(ctx, scope); err != nil {
			return err
		}
	}
	if status.Count != 1 {
		history := &History{actions: n.library.owner}
		page, readErr := history.List(ctx, first, 0)
		if readErr != nil {
			return fmt.Errorf("missing queue item and unable to read history: %w", readErr)
		}
		return fmt.Errorf("expected one item queued, got %d (recorded=%d sequential=%t)", status.Count, len(page.Rows), status.Preferences.Sequential)
	}
	history := &History{actions: n.library.owner}
	if page, err := history.List(ctx, private, 0); err != nil || len(page.Rows) != 0 {
		return fmt.Errorf("private content visible after resume: %v", err)
	}
	if page, err := history.List(ctx, first, 0); err != nil || len(page.Rows) != 1 || page.Rows[0].Preview != first {
		return fmt.Errorf("first copy missing or duplicated after resume: %v", err)
	}
	fmt.Println("verified first copy after privacy resume without recording private content")
	unbound := "00000000-0000-4000-8000-000000000000"
	var step protocol.QueueStepResult
	err = n.library.owner.DesktopCall(ctx, protocol.MethodDesktopQueueNext, protocol.QueueNextParams{
		ServiceInstanceId: scope.ServiceInstanceId, ExpectedEpoch: scope.ExpectedEpoch, ExpectedRevision: status.Revision,
		Target: protocol.QueueTarget{Darwin: &unbound},
	}, "QueueStepResult", &step)
	if err == nil {
		return fmt.Errorf("accepted an unbound queue destination")
	}
	if err := n.library.ClearPasteQueueOwned(ctx, protocol.QueueReplaceParams{
		ServiceInstanceId: scope.ServiceInstanceId, ExpectedEpoch: scope.ExpectedEpoch, ExpectedRevision: &status.Revision, Ids: []int64{},
	}); err != nil {
		return fmt.Errorf("queue changed on rejected destination: %w", err)
	}
	if err := configure("false"); err != nil {
		return err
	}
	fmt.Println("verified sequential capture, unbound target rejection and queue clearing")
	return nil
}

// Only the app's own NSWindow receives these local mouse events.
func clickFirstHistoryCard(n *nativeMain) error {
	if !n.shell.passivePointer || n.list.List == nil {
		return fmt.Errorf("non-activating history panel not ready")
	}
	list := n.list.List.Bounds()
	if list.W <= 0 || list.H < 25 {
		return fmt.Errorf("history card has no visible bounds")
	}
	win := objc.ID(n.window.NativeHandle())
	_, height := n.window.ContentSize()
	// The centre of a narrow normal-mode header can be the Edit
	// button. Select the body of the single filtered row below it.
	rowHeight := n.list.List.ContentHeight()
	bodyY := min(list.H-6, min(rowHeight*0.72, float32(53)))
	p := appKitPoint{float64(list.X + list.W*0.23), float64(height) - float64(list.Y+bodyY)}
	if err := appKitClick(win, p, 1, 0, false); err != nil {
		return err
	}
	fmt.Println("dispatched AppKit mouse down and up to the first history card")
	return nil
}

// Exercise a reopened, already authorized profile with the same signed helper.
// The real system consent dialog is reserved for user-initiated launches.
func verifyMacProfileAndUpdater(ctx context.Context, root string, owner **client.Client, stop *func()) error {
	id := filepath.Join(root, "profile", "profile-id")
	before, err := os.ReadFile(id)
	if err != nil {
		return err
	}
	(*stop)()
	*stop = nil
	reopened, closeHost, err := client.AuthorizeBundledDesktop(ctx, buildinfo.Version, root)
	if err != nil {
		return err
	}
	*owner, *stop = reopened, closeHost
	reopened.Close()
	after, err := os.ReadFile(id)
	if err != nil || !bytes.Equal(before, after) {
		return fmt.Errorf("profile identity changed on reopen")
	}
	result, err := client.EvaluateUpdate(ctx, "preview", []json.RawMessage{nil, nil})
	if err != nil {
		return fmt.Errorf("bundled offline update policy: %w", err)
	}
	check, err := parseNativeUpdate(result, "preview")
	if err != nil || check.Status != "unpublished" || check.CurrentVersion != buildinfo.Version {
		return fmt.Errorf("incorrect offline update decision")
	}
	fmt.Println("verified authorized profile reopen and bundled offline update policy")
	return nil
}
