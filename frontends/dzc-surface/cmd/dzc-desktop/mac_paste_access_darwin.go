package main

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

const macAppBundleID = "io.github.qiyuanhuakai.dezirclip.mygo"

// Only an explicitly confirmed action in an installed copy may reset these
// two per-app grants. The update handoff and capability probes never do so.
func resetMacPasteAccess(ctx context.Context) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	app, ok := installedMacBundle(exe)
	if !ok {
		return errors.New("paste authorization requires the installed app")
	}
	id, err := exec.CommandContext(ctx, "/usr/bin/plutil", "-extract", "CFBundleIdentifier", "raw", "-o", "-", filepath.Join(app, "Contents/Info.plist")).Output()
	if err != nil || strings.TrimSpace(string(id)) != macAppBundleID {
		return errors.New("unrecognized Mac application bundle")
	}
	return resetPasteGrants(ctx, func(ctx context.Context, name string, args ...string) error {
		return exec.CommandContext(ctx, name, args...).Run()
	})
}

func resetPasteGrants(ctx context.Context, run func(context.Context, string, ...string) error) error {
	var failed error
	for _, service := range []string{"PostEvent", "Accessibility"} {
		if err := ctx.Err(); err != nil {
			return errors.Join(failed, err)
		}
		if err := run(ctx, "/usr/bin/tccutil", "reset", service, macAppBundleID); err != nil {
			failed = errors.Join(failed, err)
		}
	}
	return failed
}
