package main

import (
	"context"
	"github.com/MoeForge/moego/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/qiyuanhuakai/dezirclip/clients/go/client"
	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/internal/buildinfo"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/internal/desktop/platform"
)

func run() error {
	ctx := context.Background()
	started := time.Now()
	arg := ""
	if len(os.Args) > 2 {
		return errors.New("unexpected arguments")
	}
	if len(os.Args) == 2 {
		arg = os.Args[1]
	}
	root, err := os.UserConfigDir()
	if err != nil {
		return err
	}
	root = filepath.Join(root, "DezirClip")
	switch arg {
	case "--build-info":
		return json.NewEncoder(os.Stdout).Encode(buildinfo.DesktopReport())
	case "--verify-bundle":
		root, err = os.MkdirTemp("", "dzc-verify-")
		if err != nil {
			return err
		}
		defer os.RemoveAll(root)
	case "", "--show", "--minimized":
	default:
		return errors.New("unexpected macOS arguments")
	}
	owner, stop, err := launchDarwinProfile(ctx, root, arg != "--verify-bundle")
	if err != nil {
		return fmt.Errorf("launch bundled host: %w", err)
	}
	defer func() {
		if stop != nil {
			stop()
		}
	}()
	owner.Close()
	if arg == "--verify-bundle" {
		if err := verifyMacProfileAndUpdater(ctx, root, &owner, &stop); err != nil {
			return err
		}
		library := &Library{owner: owner}
		status, err := library.Status(ctx)
		if err != nil {
			return err
		}
		if _, err = library.reader().PreferenceValues(ctx, status.State); err != nil {
			return err
		}
		if _, err := (&History{actions: owner}).List(ctx, "", 0); err != nil {
			return err
		}
		fmt.Println("verified bundled desktop session")
		if hostedVerification() {
			if err := verifyDarwinHistory(ctx, &History{actions: owner}); err != nil {
				return fmt.Errorf("bundled clipboard check: %w", err)
			}
		}
	}
	mygo.App.SetName("DezirClip")
	verified, controlsReady := false, false
	var verificationErr error
	var desktop *darwinDesktop
	quitting := false
	err = runMainWindow(ctx, owner, started, "", func(n *nativeMain) bool {
		w, shell := n.window, n.shell
		n.resetMacPasteAccess = resetMacPasteAccess
		shell.sharePicker = showDarwinSharePicker
		shell.passivePointer = platform.EnablePassivePanel(w)
		w.OnClosed(mygo.App.OnDidBecomeActive(n.finishDisclosureFocus))
		w.OnFocus(n.finishDisclosureFocus)
		w.OnClosed(mygo.App.OnDidResignActive(func() {
			if n.clearProtectedRows() {
				n.syncNativeView()
				w.Invalidate()
			}
		}))
		keep := shell.keepMainAlive
		shell.keepMainAlive = func() bool {
			return quitting || desktop == nil || desktop.installing || desktop.recording || desktop.capturing.Load() || desktop.pasting.Load() || shell.dock.dialogs.Load() > 0 || keep()
		}
		w.OnClose(func(e *mygo.CloseEvent) {
			if !quitting {
				e.PreventDefault()
				shell.hideMain(w)
			}
		})
		w.OnClosed(func() {
			if desktop != nil && desktop.nativeMain == n {
				desktop.nativeMain = nil
			}
		})
		if desktop != nil {
			desktop.nativeMain = n
			n.shortcutRegistered = desktop.isShortcutRegistered
			return false
		}
		if arg == "--verify-bundle" {
			checking := false
			n.window.OnShow(func() {
				if checking {
					return
				}
				checking = true
				go func() {
					var check error
					if hostedVerification() {
						check = verifyDarwinWindow(n, desktop)
					}
					mygo.RunOnMain(func() {
						verificationErr = check
						verified = desktop != nil && desktop.nativeMain != nil && desktop.window.IsVisible() && desktop.history.State().ServiceInstanceId == owner.Hello().State.ServiceInstanceId
						mygo.App.Quit()
					})
				}()
			})
		}
		show := func(settings bool) {
			if quitting || desktop.ctx.Err() != nil {
				return
			}
			current := desktop.ensureMain()
			if !current.window.IsVisible() {
				current.actions.target.Capture(ctx)
			}
			if settings {
				current.openSettings()
			}
			current.shell.requestShow(current.window, true, false, settings)
		}
		toggle := func() {
			if current := desktop.nativeMain; current != nil && current.window.IsVisible() {
				current.shell.hideMain(current.window)
			} else {
				show(false)
			}
		}
		var setupErr error
		desktop, setupErr = newDarwinDesktop(ctx, n, toggle)
		if setupErr != nil {
			fmt.Fprintln(os.Stderr, "desktop settings:", setupErr)
			return true
		}
		n.actions.target.SetPanelHandoff(desktop.releasePasteFocus)
		if arg != "--verify-bundle" {
			desktop.scheduleUpdate(nativeUpdateStartupDelay)
		}
		if ready := takeMyGoUpdateWindowPipe(); ready != nil {
			n.macPaste.afterUpdate = true
			w.OnShow(func() {
				if ready != nil {
					_, _ = ready.WriteString(mygoUpdateWindowMarker)
					ready.Close()
					ready = nil
				}
			})
		}
		desktop.openSettingsWindow = func() { show(true) }
		if err := desktop.setMenuVisible(desktop.settings["app.hide_tray_icon"] != "true" || len(desktop.registered[mainShortcutSetting]) == 0); err != nil {
			fmt.Fprintln(os.Stderr, "menu bar:", err)
		}
		mygo.App.SetActivationPolicy(mygo.ActivationPolicyAccessory)
		mygo.App.OnActivate(func(bool) {
			if desktop.nativeMain == nil || !desktop.window.IsVisible() {
				show(false)
			}
		})
		go desktop.watchPreferences()
		mygo.App.OnBeforeQuit(func(*mygo.QuitEvent) { quitting = true })
		mygo.App.OnQuitCanceled(func() {
			quitting = false
			if desktop.pendingUpdate != nil {
				desktop.pendingUpdate.abort()
				desktop.pendingUpdate = nil
				desktop.installing = false
				desktop.publishInstall(residentUpdateStatus{Failure: errUpdateInstall.Error()})
			}
		})
		controlsReady = len(desktop.registered[mainShortcutSetting]) > 0
		mygo.App.OnWillQuit(func(*mygo.QuitEvent) { desktop.close() })
		return arg != "--minimized" && (arg != "" || !mygo.App.WasOpenedAtLogin() || !silentStartEnabled(desktop.settings))
	})
	if desktop != nil && desktop.pendingUpdate != nil {
		if err != nil {
			desktop.pendingUpdate.abort()
			return err
		}
		// The Darwin Host holds the profile lock until the lifetime pipe closes.
		stop()
		stop = nil
		return desktop.pendingUpdate.finish()
	}
	if err == nil && arg == "--verify-bundle" {
		if verificationErr != nil {
			return verificationErr
		}
		if !verified {
			return errors.New("MyGo window did not present history")
		}
		if !controlsReady {
			return errors.New("menu bar or global shortcut unavailable")
		}
		fmt.Println("verified MyGo history window, menu bar and shortcut registration")
	}
	return err
}

// Run only on disposable hosted runners, with an isolated verification profile.
// Use the same history read and copy methods as the native window.
func verifyDarwinHistory(ctx context.Context, h *History) error {
	ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	put := func(text string) error {
		cmd := exec.CommandContext(ctx, "/usr/bin/pbcopy")
		cmd.Stdin = strings.NewReader(text)
		return cmd.Run()
	}
	const sample = "DezirClip history round trip"
	if err := put(sample); err != nil {
		return err
	}
	for ctx.Err() == nil {
		page, err := h.List(ctx, sample, 0)
		var remote *client.RemoteError
		if errors.As(err, &remote) && remote.Code == protocol.WireErrorCodeBusy {
			time.Sleep(50 * time.Millisecond)
			continue
		}
		if err != nil {
			return fmt.Errorf("read history: %w", err)
		}
		if len(page.Rows) == 0 {
			time.Sleep(150 * time.Millisecond)
			continue
		}
		if err := put("replacement"); err != nil {
			return err
		}
		if _, err = h.CopyEntry(ctx, protocol.DesktopCopyParams{Id: page.Rows[0].ID,
			ServiceInstanceId: page.State.ServiceInstanceId, ExpectedEpoch: page.State.PrivacyEpoch}); err != nil {
			return fmt.Errorf("copy selected row: %w", err)
		}
		got, err := exec.CommandContext(ctx, "/usr/bin/pbpaste").Output()
		if err != nil || string(got) != sample {
			return errors.New("history copy did not restore the original text")
		}
		fmt.Println("verified system clipboard capture, search and copy through bundled Host")
		return nil
	}
	return ctx.Err()
}
