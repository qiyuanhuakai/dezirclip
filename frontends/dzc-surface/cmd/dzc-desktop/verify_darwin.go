package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/dezirclip/clients/go/client"
	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/history"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/internal/desktop/application"
)

func hostedVerification() bool {
	return os.Getenv("GITHUB_ACTIONS") == "true" && os.Getenv("RUNNER_ENVIRONMENT") == "github-hosted"
}

// Exercise the signed bundle on a disposable runner with the isolated profile
// seeded by verifyDarwinHistory. Never request an Accessibility or screen grant.
func verifyDarwinWindow(n *nativeMain, desktop *darwinDesktop) error {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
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
	canPaste, err := n.canAutoPaste(ctx)
	if err != nil {
		return fmt.Errorf("platform capability report: %w", err)
	}
	fmt.Println("verified pasteboard access and Accessibility probe, can paste:", canPaste)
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
	mygo.RunOnMain(func() {
		n.setClipboardQuery(sample)
		n.editQuery(false)
	})
	var selected int64
	if err := wait("visible history card", func() bool {
		entry := row()
		if entry.Id == 0 || n.history.Count() != 1 || n.mutating || n.history.Reading() || n.list.List == nil {
			return false
		}
		selected = entry.Id
		return n.list.List.Bounds().H > 25 && n.list.List.ContentHeight() > 10
	}); err != nil {
		return err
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
	if err := wait("external AppKit editor active after showing history", func() bool {
		target := editor()
		if target != 0 && objc.Send[bool](target, objc.RegisterName("isActive")) && !n.window.IsFocused() {
			return true
		}
		if n.window.IsFocused() {
			n.window.Blur()
		}
		if target != 0 {
			target.Send(objc.RegisterName("activateWithOptions:"), uintptr(0))
		}
		return false
	}); err != nil {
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
		return n.themeBase() == "liquid-glass" && desktop.pinned.base == "liquid-glass" && hasGlassMaterial(n.window)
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
	if err := n.preview.resident.send(ctx, residentRequest{Operation: "pin-preview", Preview: &ticket}, 5*time.Second); err != nil {
		return fmt.Errorf("pin signed sample (persisted=%t, same owner=%t): %w", ticket.Params.Id > 0, ticket.Params.ServiceInstanceId == state.ServiceInstanceId, err)
	}
	mygo.RunOnMain(func() { n.closePreview() })
	if err := wait("pinned preview body after hover closed", func() bool {
		for p := range pinnedWindows {
			if p.window.IsVisible() && p.body != nil && p.ticket.Params.Id == ticket.Params.Id && hasGlassMaterial(p.window) {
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
	selection, err = host.BeginQuickPaste(ctx, selection.State)
	if err != nil {
		return err
	}
	if err := host.PasteQuickSelection(ctx, selection, selection.State, selected); err != nil {
		return fmt.Errorf("quick selection: %w", err)
	}
	if err := host.PasteQuickSelection(ctx, selection, selection.State, selected); err == nil {
		return fmt.Errorf("quick selection reused a consumed ticket")
	}
	fmt.Println("verified quick selection and rejection of a reused ticket")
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
	for _, locale := range []string{"zh", "tw", "en", "system"} {
		if err := n.library.SetSetting(ctx, "app.language", locale, state.PrivacyEpoch); err != nil {
			return fmt.Errorf("language save: %w", err)
		}
		settings, err := n.library.reader().CurrentPreferenceValues(ctx)
		if err != nil || settings["app.language"] != locale {
			return fmt.Errorf("language readback %s: %v", locale, err)
		}
		if err := wait("menu language "+locale, func() bool {
			return desktop.tray != nil && desktop.settings["app.language"] == locale && mainLanguage(locale).menuBarLabels()[1] != ""
		}); err != nil {
			return err
		}
		if locale == "zh" {
			mygo.RunOnMain(func() { err = verifyOpenMenu(desktop) })
			if err != nil {
				return err
			}
			fmt.Println("verified all five localized AppKit menu titles")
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
	toggleHistory := func() error {
		for _, visible := range []bool{false, true} {
			var clicked bool
			mygo.RunOnMain(func() {
				if button := visibleMenuButton(); button != 0 {
					button.Send(objc.RegisterName("performClick:"), uintptr(0))
					clicked = true
				}
			})
			if !clicked {
				return fmt.Errorf("could not locate own visible menu bar button")
			}
			if err := wait(fmt.Sprintf("primary tray click visible=%v", visible), func() bool {
				return n.window.IsVisible() == visible && (!visible || n.history.State().ServiceInstanceId == state.ServiceInstanceId && n.resume == 0)
			}); err != nil {
				return err
			}
		}
		return nil
	}
	if err := toggleHistory(); err != nil {
		return err
	}
	for _, visible := range []bool{false, true} {
		if err := n.shell.SetTrayVisible(ctx, visible, state.PrivacyEpoch); err != nil {
			return fmt.Errorf("menu bar visibility: %w", err)
		}
		if err := wait(fmt.Sprintf("menu bar icon present=%v", visible), func() bool {
			return (desktop.tray != nil) == visible && (desktop.settings["app.hide_tray_icon"] == "true") != visible && (visibleMenuButton() != 0) == visible
		}); err != nil {
			return err
		}
	}
	if err := toggleHistory(); err != nil {
		return err
	}
	// Exercise the menu action while the history window is already visible.
	mygo.RunOnMain(desktop.openSettingsWindow)
	if err := wait("menu bar opens settings", func() bool {
		return n.window.IsVisible() && n.window.IsFocused() && n.showSettings && n.settingsUI != nil && n.resume == 0
	}); err != nil {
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
		// Let AppKit paint each mounted form and process its deferred probes.
		time.Sleep(180 * time.Millisecond)
	}
	mygo.RunOnMain(n.viewAction(n.closeSettings))
	return wait("settings returns to history", func() bool {
		return !n.showSettings && n.settingsUI == nil && n.list.List != nil && n.history.Count() > 0
	})
}

// Verify the AppKit backing material, not just a saved theme identifier.
func hasGlassMaterial(window *mygo.Window) bool {
	class := objc.GetClass("NSGlassEffectView")
	if class == 0 {
		class = objc.GetClass("NSVisualEffectView")
	}
	return findView(objc.ID(window.NativeHandle()).Send(objc.RegisterName("contentView")), class) != 0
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

func verifyDarwinImage(ctx context.Context, n *nativeMain, state protocol.RuntimeState, path string) error {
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
		if err := application.CopyCapturedPNG(ctx, owner, scope, data); err != nil {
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

// AppKit retains retired status windows during menu bar animations. A
// removed button may still respond to performClick but has no live tray.
func visibleMenuButton() objc.ID {
	windows := objc.ID(objc.GetClass("NSApplication")).Send(objc.RegisterName("sharedApplication")).Send(objc.RegisterName("windows"))
	for i, count := uintptr(0), uintptr(windows.Send(objc.RegisterName("count"))); i < count; i++ {
		window := windows.Send(objc.RegisterName("objectAtIndex:"), i)
		if !objc.Send[bool](window, objc.RegisterName("isVisible")) {
			continue
		}
		button := findView(window.Send(objc.RegisterName("contentView")), objc.GetClass("NSStatusBarButton"))
		if button != 0 && button.Send(objc.RegisterName("target")) != 0 && button.Send(objc.RegisterName("action")) == objc.ID(objc.RegisterName("mygoTrayClicked:")) {
			return button
		}
	}
	return 0
}

// The test only observes menus in this process. Cancel the nested AppKit
// tracking loop without clicking an action or sending system-wide input.
func verifyOpenMenu(desktop *darwinDesktop) error {
	seen := false
	selector := objc.RegisterName("checkMenu:")
	class, err := objc.RegisterClass("DZCMenuCheck", objc.GetClass("NSObject"), nil, nil, []objc.MethodDef{{
		Cmd: selector, Fn: func(_ objc.ID, _ objc.SEL, notification objc.ID) {
			menu := notification.Send(objc.RegisterName("object"))
			modes := objc.ID(objc.GetClass("NSArray")).Send(objc.RegisterName("arrayWithObject:"), darwinString("NSEventTrackingRunLoopMode"))
			loop := objc.ID(objc.GetClass("NSRunLoop")).Send(objc.RegisterName("currentRunLoop"))
			loop.Send(objc.RegisterName("performSelector:target:argument:order:modes:"), objc.RegisterName("cancelTrackingWithoutAnimation"), menu, 0, 0, modes)
			want := mainLanguage("zh").menuBarLabels()
			if int(menu.Send(objc.RegisterName("numberOfItems"))) != len(want) {
				return
			}
			for index, label := range want {
				item := menu.Send(objc.RegisterName("itemAtIndex:"), index)
				title := item.Send(objc.RegisterName("title"))
				if !objc.Send[bool](title, objc.RegisterName("isEqualToString:"), darwinString(label)) {
					return
				}
			}
			seen = true
		},
	}})
	if err != nil {
		return err
	}
	observer := objc.ID(class).Send(objc.RegisterName("new"))
	defer observer.Send(objc.RegisterName("release"))
	center := objc.ID(objc.GetClass("NSNotificationCenter")).Send(objc.RegisterName("defaultCenter"))
	center.Send(objc.RegisterName("addObserver:selector:name:object:"), observer, selector, darwinString("NSMenuDidBeginTrackingNotification"), 0)
	defer center.Send(objc.RegisterName("removeObserver:"), observer)
	desktop.showMenuBar()
	if !seen {
		return fmt.Errorf("AppKit menu did not open with Chinese titles")
	}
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
	if err != nil || status.Count != 0 || !status.Preferences.Sequential || status.Preferences.PasteMethod != "cmd_v" {
		return fmt.Errorf("initial queue status: %v", err)
	}
	copy := exec.CommandContext(ctx, "/usr/bin/pbcopy")
	copy.Stdin = strings.NewReader("DezirClip queue sample")
	if err := copy.Run(); err != nil {
		return err
	}
	for attempts := 0; attempts < 60 && status.Count == 0; attempts++ {
		time.Sleep(100 * time.Millisecond)
		if status, err = n.library.PasteQueueStatusOwned(ctx, scope); err != nil {
			return err
		}
	}
	if status.Count != 1 {
		return fmt.Errorf("expected one item queued, got %d", status.Count)
	}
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

// AppKit coordinates use the bottom left of this window. There is no
// CGEventPost, cursor movement or Accessibility grant in this test.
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
	type point struct{ X, Y float64 }
	// The centre of a narrow normal-mode header can be the Edit
	// button. Select the body of the single filtered row below it.
	rowHeight := n.list.List.ContentHeight()
	bodyY := min(list.H-6, min(rowHeight*0.72, float32(53)))
	p := point{float64(list.X + list.W*0.23), float64(height) - float64(list.Y+bodyY)}
	signature := objc.RegisterName("mouseEventWithType:location:modifierFlags:timestamp:windowNumber:context:eventNumber:clickCount:pressure:")
	var mouse func(objc.ID, objc.SEL, uint, point, uint, float64, int, objc.ID, int, int, float32) objc.ID
	fn, err := purego.Dlsym(purego.RTLD_DEFAULT, "objc_msgSend")
	if err != nil {
		return err
	}
	purego.RegisterFunc(&mouse, fn)
	events := objc.ID(objc.GetClass("NSEvent"))
	number := int(win.Send(objc.RegisterName("windowNumber")))
	for _, kind := range []uint{1, 2} {
		event := mouse(events, signature, kind, p, 0, 0, number, 0, 0, 1, 1)
		if event == 0 {
			return fmt.Errorf("cannot construct AppKit history click")
		}
		win.Send(objc.RegisterName("sendEvent:"), event)
	}
	fmt.Println("dispatched AppKit mouse down and up to the first history card")
	return nil
}
