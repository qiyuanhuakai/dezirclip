package main

import (
	"context"
	"debug/macho"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"golang.org/x/sys/unix"
)

const macUpdatePipe = "DZC_MYGO_MAC_UPDATE_READY"

func mygoUpdateTarget() (string, string) {
	exe, err := os.Executable()
	if err != nil {
		return "", "updater_support_unavailable"
	}
	app, installed := installedMacBundle(exe)
	if !installed || unix.Access(filepath.Dir(app), unix.W_OK|unix.X_OK) != nil {
		return "", "updater_support_mac_location"
	}
	return app, "updater_support_dmg"
}

func installedMacBundle(exe string) (string, bool) {
	exe, err := filepath.EvalSymlinks(exe)
	if err != nil {
		return "", false
	}
	app := filepath.Dir(filepath.Dir(filepath.Dir(exe)))
	home, err := os.UserHomeDir()
	if err != nil || exe != filepath.Join(app, "Contents/MacOS/DezirClip") ||
		(app != "/Applications/DezirClip.app" && app != filepath.Join(home, "Applications", "DezirClip.app")) {
		return "", false
	}
	return app, true
}

func preflightMyGoUpdate(ctx context.Context, request *mygoInstallRequest) error {
	if target, support := mygoUpdateTarget(); target == "" || request.Support != support {
		return errUpdateInstall
	}
	return ctx.Err()
}

func prepareMyGoUpdate(request mygoInstallRequest) (*mygoUpdateHandoff, error) {
	target, support := mygoUpdateTarget()
	if target == "" || request.Support != support {
		return nil, errUpdateInstall
	}
	return stageMacUpdate(request, target)
}

func stageMacUpdate(request mygoInstallRequest, target string) (*mygoUpdateHandoff, error) {
	if err := request.validate(); err != nil {
		return nil, err
	}
	previous, err := os.Lstat(target)
	if err != nil || !previous.IsDir() {
		return nil, errUpdateInstall
	}
	// Keep the replacement on the installation volume. Never detach or remove
	// a directory that may still be a mounted filesystem.
	staging, err := os.MkdirTemp(filepath.Dir(target), ".dezirclip-install-")
	if err != nil {
		return nil, errUpdateInstall
	}
	cleanup := func() { _ = os.RemoveAll(staging) }
	candidate := filepath.Join(staging, "DezirClip.app")
	if err := copyMacUpdate(request, candidate); err != nil {
		cleanup()
		return nil, err
	}
	if err := verifyMacSigningContinuity(target, candidate); err != nil {
		cleanup()
		return nil, err
	}
	return &mygoUpdateHandoff{
		abort: cleanup,
		finish: func() error {
			current, err := os.Lstat(target)
			if err != nil || !os.SameFile(previous, current) {
				cleanup()
				return errUpdateInstall
			}
			return swapMacUpdate(target, candidate, cleanup, startMacUpdate)
		},
	}, nil
}

func copyMacUpdate(request mygoInstallRequest, candidate string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	mount, err := os.MkdirTemp(filepath.Dir(request.Path), "volume-")
	if err != nil {
		return errUpdateInstall
	}
	defer os.Remove(mount)
	if err := exec.CommandContext(ctx, "/usr/bin/hdiutil", "attach", "-readonly", "-nobrowse", "-noautoopen", "-mountpoint", mount, request.Path).Run(); err != nil {
		return errUpdateInstall
	}
	defer func() {
		detach, stop := context.WithTimeout(context.Background(), 20*time.Second)
		defer stop()
		_ = exec.CommandContext(detach, "/usr/bin/hdiutil", "detach", mount).Run()
	}()
	source := filepath.Join(mount, "DezirClip.app")
	if info, err := os.Lstat(source); err != nil || !info.IsDir() {
		return errUpdateVerification
	}
	if err := exec.CommandContext(ctx, "/usr/bin/ditto", source, candidate).Run(); err != nil {
		return errUpdateInstall
	}
	return verifyMacBundle(ctx, candidate, request.Version)
}

// An ad hoc signature is bound to one build. Once the installed app uses a
// stable signer, an update must satisfy the existing designated requirement
// of the UI and each bundled helper.
func verifyMacSigningContinuity(installed, candidate string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	for _, member := range []string{"", "Contents/Helpers/dzc-darwin-host", "Contents/Helpers/dzc"} {
		if err := verifyMacSigner(ctx, filepath.Join(installed, member), filepath.Join(candidate, member)); err != nil {
			return err
		}
	}
	return nil
}

func verifyMacSigner(ctx context.Context, installed, candidate string) error {
	show := exec.CommandContext(ctx, "/usr/bin/codesign", "--display", "--verbose=2", "-r-", installed)
	show.Env = append(show.Environ(), "LC_ALL=C")
	raw, err := show.CombinedOutput()
	if err != nil {
		return errUpdateVerification
	}
	requirement, err := macUpdateRequirement(string(raw))
	if err != nil {
		return err
	}
	if requirement != "" && exec.CommandContext(ctx, "/usr/bin/codesign", "--verify", "--strict", "-R="+requirement, candidate).Run() != nil {
		return errUpdateVerification
	}
	return nil
}

func macUpdateRequirement(description string) (string, error) {
	var requirement string
	for line := range strings.SplitSeq(description, "\n") {
		if line == "Signature=adhoc" {
			return "", nil
		}
		if value, found := strings.CutPrefix(line, "designated => "); found {
			requirement = strings.TrimSpace(value)
		}
	}
	if requirement == "" {
		return "", errUpdateVerification
	}
	return requirement, nil
}

func verifyMacBundle(ctx context.Context, app, version string) error {
	if exec.CommandContext(ctx, "/usr/bin/codesign", "--verify", "--deep", "--strict", app).Run() != nil {
		return errUpdateVerification
	}
	contents := filepath.Join(app, "Contents")
	for key, expected := range map[string]string{
		"CFBundleIdentifier": macAppBundleID,
		"CFBundleExecutable": "DezirClip", "DezirClipCoreVersion": version,
	} {
		value, err := exec.CommandContext(ctx, "/usr/bin/plutil", "-extract", key, "raw", "-o", "-", filepath.Join(contents, "Info.plist")).Output()
		if err != nil || strings.TrimSpace(string(value)) != expected {
			return errUpdateVerification
		}
	}
	for _, member := range []string{"MacOS/DezirClip", "Helpers/dzc-darwin-host", "Helpers/dzc"} {
		path := filepath.Join(contents, member)
		resolved, err := filepath.EvalSymlinks(path)
		if err != nil || resolved != path || unix.Access(path, unix.X_OK) != nil {
			return errUpdateVerification
		}
		file, err := macho.Open(path)
		if err != nil {
			return errUpdateVerification
		}
		file.Close()
		if file.Type != macho.TypeExec || file.Cpu != map[string]macho.Cpu{"amd64": macho.CpuAmd64, "arm64": macho.CpuArm64}[runtime.GOARCH] {
			return errUpdateVerification
		}
	}
	return nil
}

var errMacStartPending = errors.New("new application has not confirmed startup")

func swapMacUpdate(target, candidate string, cleanup func(), start func(string) error) error {
	swap := func() error { return unix.RenamexNp(candidate, target, unix.RENAME_SWAP) }
	if err := swap(); err != nil {
		cleanup()
		return errors.Join(errUpdateInstall, err, start(target))
	}
	if err := start(target); err != nil {
		// A slow app may still hold the profile. Never exchange its files or
		// launch another writer until we know it exited.
		if errors.Is(err, errMacStartPending) {
			return fmt.Errorf("%w (backup %s)", err, candidate)
		}
		if rollback := swap(); rollback != nil {
			return fmt.Errorf("rollback failed (backup %s): %w", candidate, rollback)
		}
		cleanup()
		return errors.Join(errUpdateInstall, err, start(target))
	}
	cleanup()
	return nil
}

func takeMyGoUpdateWindowPipe() *os.File {
	if os.Getenv(macUpdatePipe) != "1" {
		return nil
	}
	os.Unsetenv(macUpdatePipe)
	var stat unix.Stat_t
	if unix.Fstat(3, &stat) != nil || stat.Mode&unix.S_IFMT != unix.S_IFIFO {
		return nil
	}
	unix.CloseOnExec(3)
	return os.NewFile(3, "update-ready")
}

func macUpdateLaunch(ctx context.Context, app, arg string, writer *os.File) *exec.Cmd {
	child := exec.CommandContext(ctx, filepath.Join(app, "Contents/MacOS/DezirClip"), arg)
	child.ExtraFiles = []*os.File{writer}
	child.Env = append(child.Environ(), macUpdatePipe+"=1")
	child.Stderr = os.Stderr
	return child
}

func startMacUpdate(app string) error {
	reader, writer, err := os.Pipe()
	if err != nil {
		return err
	}
	defer reader.Close()
	defer writer.Close()
	child := macUpdateLaunch(context.Background(), app, "--show", writer)
	if err := child.Start(); err != nil {
		return err
	}
	writer.Close()
	exited := make(chan struct{})
	go func() { _ = child.Wait(); close(exited) }()
	ready := make(chan bool, 1)
	go func() {
		buf := make([]byte, len(mygoUpdateWindowMarker))
		_, err := io.ReadFull(reader, buf)
		ready <- err == nil && string(buf) == mygoUpdateWindowMarker
	}()
	timeout := time.After(60 * time.Second)
	select {
	case <-timeout:
		return errMacStartPending
	case ok := <-ready:
		if ok {
			return nil
		}
	}
	select {
	case <-exited:
		return errUpdateInstall
	case <-timeout:
		return errMacStartPending
	}
}

func registerMiddleShortcut(func()) error { return errors.New("mouse shortcuts unavailable") }
func unregisterMiddleShortcut()           {}
