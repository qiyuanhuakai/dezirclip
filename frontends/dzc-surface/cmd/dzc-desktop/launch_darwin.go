package main

import (
	"context"
	"encoding/json"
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
	owner, stop, err := client.LaunchBundledDesktop(ctx, buildinfo.Version, root)
	if err != nil {
		return fmt.Errorf("launch bundled host: %w", err)
	}
	defer stop()
	owner.Close()
	if arg == "--verify-bundle" {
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
		if os.Getenv("GITHUB_ACTIONS") == "true" && os.Getenv("RUNNER_ENVIRONMENT") == "github-hosted" {
			if err := verifyDarwinHistory(ctx, &History{actions: owner}); err != nil {
				return fmt.Errorf("bundled clipboard check: %w", err)
			}
		}
	}
	mygo.App.SetName("DezirClip")
	verified, controlsReady := false, false
	err = runMainWindow(ctx, owner, started, func(n *nativeMain) bool {
		if arg == "--verify-bundle" {
			n.window.OnShow(func() {
				time.AfterFunc(400*time.Millisecond, func() {
					mygo.RunOnMain(func() {
						verified = n.window.IsVisible() && n.history.State().ServiceInstanceId == owner.Hello().State.ServiceInstanceId
						mygo.App.Quit()
					})
				})
			})
		}
		w, shell := n.window, n.shell
		// This process owns the helper, so hiding cannot destroy the launcher.
		shell.keepMainAlive = func() bool { return true }
		show := func(settings bool) {
			if w.IsDestroyed() {
				return
			}
			if !w.IsVisible() {
				n.actions.target.Capture(ctx)
			}
			if settings {
				n.openSettings()
			}
			shell.requestShow(w, true, false, settings)
		}
		toggle := func() {
			if w.IsVisible() {
				shell.hideMain(w)
			} else {
				show(false)
			}
		}
		tray := newResidentTray(trayIcon, []residentTrayAction{
			{label: "DezirClip", run: toggle},
			{label: "Settings…", run: func() { show(true) }},
			{label: "Accessibility…", run: func() {
				_ = mygo.Shell.OpenExternal("x-apple.systempreferences:com.apple.preference.security?Privacy_Accessibility")
			}},
			{label: "Quit DezirClip", run: mygo.App.Quit},
		})
		if err := tray.SetVisible(true); err != nil {
			fmt.Fprintln(os.Stderr, "menu bar:", err)
			return true
		}
		mygo.App.SetActivationPolicy(mygo.ActivationPolicyAccessory)
		quitting := false
		mygo.App.OnBeforeQuit(func(*mygo.QuitEvent) { quitting = true })
		mygo.App.OnQuitCanceled(func() { quitting = false })
		w.OnClose(func(e *mygo.CloseEvent) {
			if !quitting {
				e.PreventDefault()
				shell.hideMain(w)
			}
		})
		const shortcut = "Command+Shift+V"
		if err := mygo.GlobalShortcut.Register(shortcut, toggle); err != nil {
			fmt.Fprintln(os.Stderr, "shortcut:", err)
		} else {
			controlsReady = true
		}
		mygo.App.OnWillQuit(func(*mygo.QuitEvent) { mygo.GlobalShortcut.Unregister(shortcut); tray.Close() })
		return arg != "--minimized"
	})
	if err == nil && arg == "--verify-bundle" {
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
		if err != nil {
			return err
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
			return err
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
