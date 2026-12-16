package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"
	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/internal/desktop/application"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/internal/desktop/platform"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/surfaces/quickpaste"
)

// macOS keeps the tray, panel and floating previews in the signed launcher.
// All AppKit and registration changes run on the same event thread.
type darwinDesktop struct {
	*nativeMain
	mainShell          *DesktopShell
	library            *Library
	buildWindow        func()
	ctx                context.Context
	capturing          atomic.Bool
	pasting            atomic.Bool
	panel              *quickpaste.Panel
	tray               *mygo.Tray
	privacyIcon        bool
	openSettingsWindow func()
	settings           map[string]string
	registered         map[string]map[string]bool
	actions            map[string]func()
	recording          bool
	refresh            func()
	pinned             nativeSurfaceAppearance
	cancel             context.CancelFunc
	updateTimer        *time.Timer
	updateChecks       map[string]*nativeUpdateCheck
	checking           map[string]bool
	pendingUpdate      *mygoUpdateHandoff
	installing         bool
}

// The menu bar, global shortcuts and the helper lifetime pipe survive a
// destroyed history window. Rebuild its entire view tree on the AppKit thread.
func (d *darwinDesktop) ensureMain() *nativeMain {
	if d.nativeMain == nil {
		d.buildWindow()
	}
	return d.nativeMain
}

func newDarwinDesktop(ctx context.Context, n *nativeMain, toggle func()) (*darwinDesktop, error) {
	owner := n.library.owner
	read, done := context.WithTimeout(ctx, 4*time.Second)
	settings, err := n.library.reader().CurrentPreferenceValues(read)
	done()
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithCancel(ctx)
	d := &darwinDesktop{nativeMain: n, mainShell: n.shell, library: n.library, buildWindow: n.shell.rebuildMain, ctx: ctx, panel: quickpaste.NewDesktopPanel(owner, placeWindowAtCursor),
		settings: settings, registered: map[string]map[string]bool{}, cancel: cancel}
	d.actions = map[string]func(){
		mainShortcutSetting:     toggle,
		"app.sequential_hotkey": func() { d.pasteShortcut(false) },
		"app.rich_paste_hotkey": func() { d.pasteShortcut(true) },
		regionKey:               func() { d.screenshotShortcut(false) },
		fullKey:                 func() { d.screenshotShortcut(true) },
		"app.search_hotkey": func() {
			n := d.ensureMain()
			if !n.window.IsVisible() {
				n.actions.target.Capture(ctx)
			}
			n.shell.requestShow(n.window, true, false, true)
			n.showSettings, n.showEmoji = false, false
			if n.tagLibrary != nil {
				n.closeTagLibrary()
			}
			n.requestSearchFocus()
			n.syncNativeView()
		},
		"app.privacy_session_hotkey": func() {
			go func() {
				call, stop := context.WithTimeout(ctx, 4*time.Second)
				defer stop()
				var state protocol.PrivacyState
				if err := owner.DesktopCall(call, protocol.MethodPrivacyToggle, protocol.EmptyParams{}, "PrivacyState", &state); err != nil {
					log.Printf("Privacy toggle: %v", err)
					d.reportShortcutFailure(privacyShortcutFailure)
				}
			}()
		},
	}
	d.panel.SetShortcutRecorder(d.record)
	n.shortcutRegistered = d.isShortcutRegistered
	d.refresh = bindResidentAppearance(ctx, owner, d.panel, settings, true, func(style nativeSurfaceAppearance) {
		d.pinned = style
		refreshPinnedAppearance(owner, style)
	}, d.applySettings)
	n.shell.nativeSettingsChanged = func(settings map[string]string) {
		if nativePopupStyleChanged(d.settings, settings) || d.settings["app.preview_opacity"] != settings["app.preview_opacity"] {
			d.refresh()
		}
		d.applySettings(settings)
	}
	d.updateChecks = make(map[string]*nativeUpdateCheck)
	d.checking = make(map[string]bool)
	n.shell.resident.local = d.request
	return d, nil
}

// A permanently attached NSStatusItem menu intercepts both mouse buttons.
// Attach it only while tracking a secondary (including Control) click and
// resolve the labels from the latest preferences each time the menu opens.
func (d *darwinDesktop) newMenuBar() (*mygo.Tray, error) {
	tray, err := mygo.NewTray(mygo.TrayOptions{Icon: trayIcon, ToolTip: "DezirClip"})
	if err != nil {
		return nil, err
	}
	tray.OnClick(d.actions[mainShortcutSetting])
	tray.OnRightClick(d.showMenuBar)
	return tray, nil
}

func (d *darwinDesktop) showMenuBar() {
	tray := d.tray
	if tray == nil {
		return
	}
	labels := mainLanguage(d.settings["app.language"]).menuBarLabels()
	actions := [...]func(){d.actions[mainShortcutSetting], d.openSettingsWindow, d.panel.ShowDesktop, openAccessibilitySettings, mygo.App.Quit}
	items := make([]*mygo.MenuItem, 0, len(actions))
	for i, run := range actions {
		items = append(items, &mygo.MenuItem{Label: labels[i], Disabled: i == 2 && d.settings["app.quick_paste_enabled"] == "false",
			Click: func(*mygo.MenuItem, *mygo.Window) { run() }})
	}
	tray.SetMenu(mygo.NewMenu(items))
	defer tray.SetMenu(nil)
	tray.PopUpMenu()
}

func (d *darwinDesktop) reportShortcutFailure(reason desktopActionFailure) {
	mygo.RunOnMain(func() {
		if d.ctx.Err() == nil {
			d.mainShell.reportActionFailure(d.nativeMain, reason)
		}
	})
}

func (d *darwinDesktop) releasePasteFocus(ctx context.Context) bool {
	ready := false
	mygo.RunOnMain(func() {
		n := d.nativeMain
		if ctx.Err() == nil && n != nil && n.session != nil && n.mutating {
			ready = platform.ReleasePanelKey(n.window)
		}
	})
	return ready
}

func (d *darwinDesktop) pasteShortcut(rich bool) {
	if !d.pasting.CompareAndSwap(false, true) {
		return
	}
	// Capture the selected editor synchronously. A later foreground app
	// must never receive an earlier shortcut's clipboard contents.
	perform, err := application.PrepareShortcutPaste(d.library.owner, rich)
	if err != nil {
		d.pasting.Store(false)
		log.Printf("Paste shortcut target unavailable: %v", err)
		d.reportShortcutFailure(pasteShortcutFailure)
		return
	}
	go func() {
		defer d.pasting.Store(false)
		if err := perform(); err != nil {
			log.Printf("Paste shortcut failed: %v", err)
			d.reportShortcutFailure(pasteShortcutFailure)
		}
	}()
}

func (d *darwinDesktop) record(key string) bool {
	if !d.recording || d.nativeMain == nil {
		return false
	}
	d.receiveShortcut(recordingEvent{Recording: true, Hotkey: key})
	return true
}

func (d *darwinDesktop) change(key, value string, save func() error) error {
	if d.registered[key] == nil {
		d.registered[key] = make(map[string]bool)
	}
	action := d.actions[key]
	if action == nil {
		return errors.New("invalid bundled shortcut")
	}
	if key == mainShortcutSetting {
		// A middle-click imported from X11 must not roll back valid keyboard
		// registrations. The save closure still receives the original list.
		value = strings.Join(mainHotkeyClaims(value, true), "\n")
	}
	return changeMainHotkeys(d.registered[key], value, func(chord string) error {
		return registerMainShortcut(chord, func() {
			if !d.record(chord) {
				action()
			}
		})
	}, unregisterMainShortcut, save)
}

func (d *darwinDesktop) isShortcutRegistered(setting, chord string) bool {
	if setting == "app.quick_paste_hotkey" {
		return mainShortcutName(d.panel.RegisteredShortcut()) == chord
	}
	return d.registered[setting][chord]
}

func (d *darwinDesktop) applySettings(settings map[string]string) {
	for key := range d.actions {
		if d.registered[key] == nil || darwinShortcut(d.settings, key) != darwinShortcut(settings, key) {
			if err := d.change(key, darwinShortcut(settings, key), func() error { return nil }); err != nil {
				log.Printf("Shortcut %s: %v", key, err)
			}
		}
	}
	if d.settings["app.quick_paste_hotkey"] != settings["app.quick_paste_hotkey"] || d.settings["app.quick_paste_enabled"] != settings["app.quick_paste_enabled"] {
		if err := d.panel.RefreshShortcut(); err != nil {
			log.Printf("Quick Paste: %v", err)
		}
	}
	// If the last working shortcut is removed or cannot be reacquired,
	// keep an activation route even when the saved tray preference is hidden.
	if d.openSettingsWindow != nil {
		if err := d.setMenuVisible(settings["app.hide_tray_icon"] != "true" || len(d.registered[mainShortcutSetting]) == 0); err != nil {
			log.Printf("Menu bar: %v", err)
		}
	}
	d.settings = settings
}

func (d *darwinDesktop) close() {
	if d.updateTimer != nil {
		d.updateTimer.Stop()
	}
	d.cancel()
	d.setMenuVisible(false)
	d.panel.ClearShortcut()
	for _, keys := range d.registered {
		for key := range keys {
			unregisterMainShortcut(key)
		}
	}
}

// A direct dispatch here also keeps clipboard bodies and file paths off stdout.
func (d *darwinDesktop) request(ctx context.Context, r residentRequest) error {
	if r.Operation == "capture" {
		return d.takeScreenshot(ctx, r)
	}
	if r.Operation == "reset-settings" {
		return resetSettings(d.library.owner, r.Epoch)
	}
	err := context.Canceled
	mygo.RunOnMain(func() {
		if ctx.Err() == nil && d.ctx.Err() == nil {
			err = d.handle(ctx, r)
		}
	})
	return err
}

func (d *darwinDesktop) handle(ctx context.Context, r residentRequest) error {
	owner := d.library.owner
	switch r.Operation {
	case "update-check":
		return d.checkUpdate(r.UpdateChannel, r.UpdateNow, false)
	case "install-update":
		return d.startUpdate(r)
	case "tray":
		previous := d.tray != nil
		if !r.Visible && len(d.registered[mainShortcutSetting]) == 0 {
			return errors.New("NoActivationShortcut")
		}
		if err := d.setMenuVisible(r.Visible); err != nil {
			return err
		}
		err := d.library.SetSetting(ctx, "app.hide_tray_icon", strconv.FormatBool(!r.Visible), r.Epoch)
		if err != nil {
			_ = d.setMenuVisible(previous)
		}
		return err
	case "pin-preview":
		return openPinnedPreview(owner, r.Preview, d.pinned, func() {})
	case "show-quick-paste":
		d.panel.ShowDesktop()
		return nil
	case "recording":
		d.recording = !r.Disabled
		return nil
	case "test-hotkey":
		return testNativeHotkey(r.Hotkey)
	case "main-hotkeys":
		if r.Instance != "" && owner.Hello().State.ServiceInstanceId != r.Instance {
			return errors.New("MainShortcutHostChanged")
		}
		return d.change(mainShortcutSetting, r.Hotkey, func() error {
			return persistMainHotkeys(owner, r.Hotkey, protocol.LibraryStateParams{ServiceInstanceId: owner.Hello().State.ServiceInstanceId, ExpectedEpoch: r.Epoch})
		})
	case "privacy-hotkey":
		return d.change("app.privacy_session_hotkey", r.Hotkey, func() error {
			_, err := d.library.SetPrivacyHotkey(ctx, r.Hotkey)
			return err
		})
	case "paste-hotkey":
		if r.Panel != "app.sequential_hotkey" && r.Panel != "app.rich_paste_hotkey" {
			return errors.New("InvalidPasteHotkey")
		}
		return d.change(r.Panel, r.Hotkey, func() error {
			return persistActionHotkey(owner, r.Panel, r.Hotkey, r.Epoch)
		})
	case "search-hotkey":
		return d.change("app.search_hotkey", r.Hotkey, func() error {
			return persistActionHotkey(owner, "app.search_hotkey", r.Hotkey, r.Epoch)
		})
	case "panel-hotkey", "native-panel":
		settings, err := d.library.reader().CurrentPreferenceValues(ctx)
		if err != nil {
			return err
		}
		switch r.Panel {
		case "screenshot":
			return d.enableScreenshots(ctx, settings, !r.Disabled, r.Epoch)
		case regionKey, fullKey:
			if settings[screenEnabled] == "false" {
				return errors.New("ScreenshotUnavailable")
			}
			return d.change(r.Panel, r.Hotkey, func() error { return persistPanelHotkey(owner, r.Panel, r.Hotkey, r.Epoch) })
		case "app.quick_paste_hotkey":
			return changeNativePanel(settings[r.Panel], r.Hotkey, func(value string) error {
				return persistPanelHotkey(owner, r.Panel, value, r.Epoch)
			}, d.panel.RefreshShortcut)
		case "quick-paste":
			const key = "app.quick_paste_enabled"
			return changeNativePanel(settings[key] != "false", !r.Disabled, func(enabled bool) error {
				return d.library.SetSetting(ctx, key, strconv.FormatBool(enabled), r.Epoch)
			}, d.panel.RefreshShortcut)
		}
	}
	return fmt.Errorf("unsupported bundled operation %q", r.Operation)
}

func (d *darwinDesktop) setMenuVisible(visible bool) error {
	if visible == (d.tray != nil) {
		return nil
	}
	if !visible {
		d.tray.Destroy()
		d.tray = nil
		return nil
	}
	tray, err := d.newMenuBar()
	if err != nil {
		return err
	}
	d.tray = tray
	if d.privacyIcon {
		_ = tray.SetIcon(privacyTrayIcon, false)
	}
	return nil
}

func (d *darwinDesktop) watchPreferences() {
	refresh := func(reset bool) {
		mygo.RunOnMain(func() {
			if d.ctx.Err() != nil {
				return
			}
			if reset {
				d.panel.ClearShortcut()
				for _, registered := range d.registered {
					for key := range registered {
						unregisterMainShortcut(key)
					}
				}
				clear(d.registered)
				if err := d.panel.RefreshShortcut(); err != nil {
					log.Printf("Quick Paste: %v", err)
				}
			}
			d.refresh()
		})
	}
	refreshPrivacy := func() {
		ctx, cancel := context.WithTimeout(d.ctx, 3*time.Second)
		defer cancel()
		status, err := d.library.Status(ctx)
		if err != nil {
			return
		}
		mygo.RunOnMain(func() {
			if d.ctx.Err() != nil {
				return
			}
			d.privacyIcon = status.Privacy.Active
			if d.tray != nil {
				icon := trayIcon
				if d.privacyIcon {
					icon = privacyTrayIcon
				}
				_ = d.tray.SetIcon(icon, false)
			}
		})
	}
	refreshPrivacy()
	update := func() { refresh(false) }
	watchSettingsReset(d.ctx, d.library.owner, func() { refresh(true) }, update, update, refreshPrivacy)
}
