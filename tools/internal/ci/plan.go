// Package ci owns the allowlist of CI requests and the admission checks
// shared by manual runs, PRs and the independently built release candidate.
package ci

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strings"

	"github.com/MoeForge/moego/json"
	"github.com/qiyuanhuakai/dezirclip/tools/internal/artifact"
)

type request struct {
	Mode    string `json:"mode"`
	Full    *bool  `json:"full_validation"`
	Source  bool   `json:"source_acceptance"`
	Darwin  bool   `json:"macos_native_probe"`
	Drag    bool   `json:"native_file_drag_only"`
	Package bool   `json:"windows_x64_mygo_test_package"`
	Crash   bool   `json:"windows_service_crash_stacks"`
}

func (r request) resolve(event string) (string, error) {
	mode := r.Mode
	if mode == "" {
		mode = "auto"
	}
	for _, v := range []struct {
		requested bool
		mode      string
	}{{r.Source, "source-acceptance"}, {r.Darwin, "darwin-native"}, {r.Drag, "native-file-drag"}, {r.Package, "mygo-package"}, {r.Crash, "windows-service-startup"}} {
		if !v.requested {
			continue
		}
		if mode != "auto" {
			return "", errors.New("select just one named mode or focused input")
		}
		mode = v.mode
	}
	switch event {
	case "workflow_dispatch":
		switch mode {
		case "auto":
			if r.Full != nil && !*r.Full {
				return "development", nil
			}
			return "full", nil
		case "development", "full", "legacy-mygo-installer", "source-acceptance", "darwin-native", "native-file-drag", "mygo-package", "windows-service-startup":
			return mode, nil
		}
	case "push", "pull_request":
		// workflow_call retains the caller's original event.
		if mode == "source-acceptance" && event == "push" {
			return mode, nil
		}
		if mode == "auto" {
			return "development", nil
		}
	}
	return "", fmt.Errorf("unsupported request %s on %s", mode, event)
}

var installerInputs = []string{
	".github/workflows/ci.yml", ".github/workflows/release.yml", "scripts/mygo-installer.nsi",
	"scripts/tests/mygo-*-windows.*", "scripts/tests/service-process-receipt.ps1", "packaging/icons/icon.ico",
	"tools/internal/acceptance/*windows.go", "tools/internal/bundle", "tools/internal/winicon", "packaging/windows",
}

// Fail towards a full installer test on a new branch, force-push or a shallow checkout.
func changed(root, base string) bool {
	if !artifact.IsRevision(base) || base == strings.Repeat("0", 40) {
		return true
	}
	cmd := exec.Command("git", append([]string{"diff", "--quiet", base, "HEAD", "--"}, installerInputs...)...)
	cmd.Dir = root
	return cmd.Run() != nil
}

type target struct {
	Name string `json:"name"`
	OS   string `json:"platform"`
}

var platforms = []target{
	{"linux-x86_64", "ubuntu-24.04"}, {"windows-x86_64", "windows-latest"},
	{"linux-aarch64", "ubuntu-24.04-arm"}, {"windows-aarch64", "windows-11-arm"},
}

type plan struct {
	Mode        string   `json:"mode"`
	Development bool     `json:"development"`
	Installer   bool     `json:"installer"`
	Desktop     bool     `json:"desktop"`
	Targets     []target `json:"targets"`
}

func selectPlan(mode string, installerChanged bool) plan {
	p := plan{Mode: mode, Development: slices.Contains([]string{"development", "full", "source-acceptance"}, mode), Targets: []target{}}
	p.Installer = mode == "legacy-mygo-installer" || mode == "full" || mode == "development" && installerChanged
	switch mode {
	case "full":
		p.Targets = platforms
	case "native-file-drag", "source-acceptance":
		p.Targets = platforms[:2]
	case "mygo-package", "windows-service-startup":
		p.Targets = platforms[1:2]
	}
	p.Desktop = len(p.Targets) > 0
	return p
}

type outcome struct {
	Result string `json:"result"`
}

func (p plan) check(jobs map[string]outcome) error {
	required := map[string]bool{
		"ci-desktop-plan": true, "contracts": p.Development || p.Desktop,
		"rust-development": p.Development, "go-development": p.Development,
		"desktop": p.Desktop, "mygo-installer": p.Installer, "standalone-cli": p.Mode == "full", "darwin-native": p.Mode == "darwin-native",
	}
	if len(jobs) != len(required) {
		return errors.New("incomplete or unexpected CI job set")
	}
	for id, need := range required {
		want := "skipped"
		if need {
			want = "success"
		}
		if got := jobs[id].Result; got != want {
			return fmt.Errorf("job %s: expected %s, got %q", id, want, got)
		}
	}
	return nil
}

func Command(root string, args []string) error {
	if len(args) != 1 {
		return errors.New("expected ci plan or check")
	}
	var r request
	if raw := os.Getenv("DZC_CI_INPUTS"); raw != "" {
		if err := json.Unmarshal([]byte(raw), &r); err != nil {
			return err
		}
	}
	event := os.Getenv("GITHUB_EVENT_NAME")
	mode, err := r.resolve(event)
	if err != nil {
		return err
	}
	p := selectPlan(mode, mode == "development" && event != "workflow_dispatch" && changed(root, os.Getenv("DZC_CI_BASE")))
	switch args[0] {
	case "plan":
		raw, e := json.Marshal(p)
		if e != nil {
			return e
		}
		fmt.Println(string(raw))
		return nil
	case "check":
		var jobs map[string]outcome
		if e := json.Unmarshal([]byte(os.Getenv("DZC_CI_RESULTS")), &jobs); e != nil {
			return e
		}
		return p.check(jobs)
	}
	return errors.New("expected ci plan or check")
}
