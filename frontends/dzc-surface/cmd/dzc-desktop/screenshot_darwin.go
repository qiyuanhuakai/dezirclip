package main

import (
	"context"
	"errors"
	"io"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/permissionflow"
	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/internal/desktop/application"
)

const (
	regionKey     = "app.screenshot_hotkey"
	fullKey       = "app.screenshot_full_hotkey"
	screenEnabled = "app.screenshot_enabled"
)

func darwinShortcut(settings map[string]string, key string) string {
	if (key == regionKey || key == fullKey) && settings[screenEnabled] == "false" {
		return ""
	}
	if key == "app.sequential_hotkey" && settings["app.sequential_mode"] != "true" {
		return ""
	}
	return settings[key]
}

func (d *darwinDesktop) enableScreenshots(ctx context.Context, settings map[string]string, enabled bool, epoch uint64) error {
	next := func(key string) string {
		if enabled {
			return settings[key]
		}
		return ""
	}
	// Each change rolls back its own native registrations if the next step
	// (including persistence) fails. A disabled panel never claims a key.
	return d.change(regionKey, next(regionKey), func() error {
		return d.change(fullKey, next(fullKey), func() error {
			return d.library.SetSetting(ctx, screenEnabled, strconv.FormatBool(enabled), epoch)
		})
	})
}

func (d *darwinDesktop) screenshotShortcut(full bool) {
	if d.settings[screenEnabled] == "false" || d.recording || d.capturing.Load() {
		return
	}
	go func() {
		read, stop := context.WithTimeout(d.ctx, 3*time.Second)
		status, err := d.library.Status(read)
		stop()
		if err == nil {
			err = d.takeScreenshot(d.ctx, residentRequest{Full: full, Instance: status.State.ServiceInstanceId, Epoch: status.State.PrivacyEpoch})
		}
		if err != nil && d.ctx.Err() == nil {
			log.Printf("Screenshot failed: %v", err)
			d.reportShortcutFailure(macCaptureShortcutFailure)
		}
	}()
}

func (d *darwinDesktop) takeScreenshot(parent context.Context, r residentRequest) error {
	return d.captureScreen(parent, r, requestScreenRecording, systemScreenSelection)
}

// Prompt only for an explicit capture. Denial is distinct from cancelling
// the system crosshair, which returns no image and no error.
func requestScreenRecording(ctx context.Context) bool {
	permission, err := permissionflow.Request(ctx, permissionflow.ScreenRecording)
	return err == nil && permission == permissionflow.Granted
}

func (d *darwinDesktop) captureScreen(parent context.Context, r residentRequest,
	authorize func(context.Context) bool, selectPNG func(context.Context, bool) ([]byte, error)) error {
	if !d.capturing.CompareAndSwap(false, true) {
		return errors.New("ScreenshotBusy")
	}
	defer d.capturing.Store(false)
	// Picking a region moves the pointer out of the window. Pause edge
	// docking without hiding, activating or recreating the history window.
	d.mainShell.dock.dialogs.Add(1)
	defer d.mainShell.dock.dialogs.Add(-1)
	ctx, stop := context.WithTimeout(parent, 110*time.Second)
	defer stop()
	status, err := d.library.Status(ctx)
	if err != nil {
		return err
	}
	if r.Instance == "" || r.Instance != status.State.ServiceInstanceId || r.Epoch != status.State.PrivacyEpoch {
		return errors.New("ScreenshotAuthorityChanged")
	}
	allowed := false
	mygo.RunOnMain(func() {
		allowed = ctx.Err() == nil && d.ctx.Err() == nil && d.settings[screenEnabled] != "false" && authorize(ctx)
	})
	if !allowed {
		return errors.New("ScreenshotUnavailable")
	}
	data, err := selectPNG(ctx, r.Full)
	if err != nil || len(data) == 0 {
		return err
	}
	scope := protocol.LibraryStateParams{ServiceInstanceId: r.Instance, ExpectedEpoch: r.Epoch}
	return application.CopyCapturedPNG(ctx, d.library.owner, scope, data)
}

// Use the system crosshair and Escape handling. Never use -c: it would
// overwrite the clipboard before checking whether the session is still valid.
func systemScreenSelection(ctx context.Context, full bool) ([]byte, error) {
	dir, err := os.MkdirTemp("", "dzc-screen-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	path := filepath.Join(dir, "selection.png")
	args := []string{"-x", "-t", "png"}
	if full {
		args = append(args, "-m")
	} else {
		args = append(args, "-i", "-s")
	}
	runErr := exec.CommandContext(ctx, "/usr/sbin/screencapture", append(args, path)...).Run()
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	file, err := os.Open(path)
	if !full && errors.Is(err, os.ErrNotExist) {
		var exit *exec.ExitError
		if runErr == nil || errors.As(runErr, &exit) && exit.ExitCode() == 1 {
			return nil, nil
		}
	}
	if err != nil {
		return nil, err
	}
	defer file.Close()
	if runErr != nil {
		return nil, runErr
	}
	data, err := io.ReadAll(io.LimitReader(file, (16<<20)+1))
	if err == nil && (len(data) == 0 || len(data) > 16<<20) {
		return nil, errors.New("InvalidScreenshotSize")
	}
	return data, err
}
