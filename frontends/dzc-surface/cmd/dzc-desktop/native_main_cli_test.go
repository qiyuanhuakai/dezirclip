package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/clitools"
)

func TestNativeCLISettingsDistinguishCurrentAndConflictingCopies(t *testing.T) {
	n := nativeMain{theme: "macos", mode: "dark", preferences: map[string]string{"app.language": "en"}}
	info := clitools.Info{
		Path: `C:\Program Files\DezirClip\dzc.exe`, Version: "0.2.0-beta.5",
		CLIGuide: `C:\Program Files\DezirClip\skills\dzc-cli`,
	}
	setInfo := func(info *clitools.Info, err error) {
		n.cli = clitools.Controller{}
		request := n.cli.Begin(clitools.Read)
		n.cli.Complete(request, clitools.Execute(context.Background(), request, clitools.Operations{
			Read: func(context.Context) (*clitools.Info, error) { return info, err },
		}))
	}
	setInfo(&info, nil)
	n.settingsUI = &nativeSettingsView{section: ui.NewSignal("tools"), bindings: make(map[uint64]func())}
	view := ui.NewTester(func() { n.cliSettings(ui.Current(), n.mainKit()) }, 360, 720)
	assertText := func(key string, exists bool) {
		t.Helper()
		if view.HasText(n.text(key)) != exists {
			t.Fatalf("%s visible: %v; texts: %v", key, !exists, view.Texts())
		}
	}
	assertText("add_to_path", true)
	assertText("cli_path_active_path", false)
	info.PathConflict, info.OnPath = true, true
	info.PathCLI, info.PathVersion = `C:\Old Tools\dzc.exe`, "0.1.0"
	n.syncSettingsView()
	view.Frame()
	assertText("cli_path_other_copy_badge", true)
	assertText("cli_path_active_path", true)
	assertText("add_to_path", false)
	if n.cliStatus().Available || !view.HasText(info.PathCLI) || !view.HasText(info.PathVersion) {
		t.Fatalf("a conflicting terminal copy was marked ready or its details were hidden: %v", view.Texts())
	}
	setInfo(nil, errors.New("read failed"))
	n.syncSettingsView()
	view.Frame()
	assertText("cli_info_load_failed", true)
	assertText("common_retry", true)
	assertText("cli_path_not_found_badge", false)
}

func TestNativeCLIReadsStagedPackage(t *testing.T) {
	wantCLI := os.Getenv("DZC_TEST_NATIVE_CLI_PACKAGE")
	if wantCLI == "" {
		t.Skip("requires the sibling CLI and both agent guides")
	}
	info, err := readNativeCLIInfo(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	assertPath := func(got, want string) {
		t.Helper()
		actual, err := os.Stat(got)
		expected, wantedErr := os.Stat(want)
		if err != nil || wantedErr != nil || !os.SameFile(actual, expected) {
			t.Fatalf("got %q, expected %q", got, want)
		}
	}
	assertPath(info.Path, wantCLI)
	assertPath(info.PathCLI, filepath.Join(filepath.Dir(os.Getenv("DZC_TEST_NATIVE_CLI_PACKAGE")), "..", "other", filepath.Base(wantCLI)))
	assertPath(info.CLIGuide, filepath.Join(filepath.Dir(wantCLI), "skills", "dzc-cli"))
	assertPath(info.ThemeGuide, filepath.Join(filepath.Dir(wantCLI), "skills", "dezirclip-theme"))
	if !info.PathConflict || !info.OnPath || info.Version == "" || info.Version != info.PathVersion {
		t.Fatalf("conflicting terminal copy was not resolved: %+v", info)
	}
}
