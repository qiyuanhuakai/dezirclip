// Package guard makes accidental use of retired project runtimes visible,
// including probes whose exit status is ignored by a caller.
package guard

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/MoeForge/moego/json"
	"github.com/MoeForge/moego/regexp"
)

var programs = []string{"node", "nodejs", "npm", "npx", "pnpm", "pnpx", "yarn", "corepack", "python", "python2", "python3", "py", "pip", "pip3", "pipx", "tauri", "deno", "bun"}

func binary(name string) string {
	if runtime.GOOS == "windows" {
		return name + ".exe"
	}
	return name
}
func Trap() bool {
	name := strings.TrimSuffix(strings.ToLower(filepath.Base(os.Args[0])), ".exe")
	if !slices.Contains(programs, name) {
		return false
	}
	path, e := os.Executable()
	if e == nil {
		f, err := os.OpenFile(filepath.Join(filepath.Dir(path), "attempts.log"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0600)
		if err == nil {
			fmt.Fprintln(f, time.Now().UTC().Format(time.RFC3339Nano), name)
			f.Close()
		}
	}
	fmt.Fprintln(os.Stderr, "retired project runtime invoked:", name)
	return true
}
func install(dir string, out io.Writer) error {
	path, e := os.Executable()
	if e != nil {
		return e
	}
	if dir == "" {
		return errors.New("expected guard directory")
	}
	if e = os.Mkdir(dir, 0755); e != nil {
		return e
	}
	// Keep one private copy so rebuilding dzc-dev cannot replace a sentinel.
	data, e := os.ReadFile(path)
	if e != nil {
		return e
	}
	first := filepath.Join(dir, binary(programs[0]))
	if e = os.WriteFile(first, data, 0755); e != nil {
		return e
	}
	existing := map[string]string{}
	for i, n := range programs {
		if f, err := exec.LookPath(n); err == nil {
			existing[n] = f
		}
		if i == 0 {
			continue
		}
		dest := filepath.Join(dir, binary(n))
		if e = os.Link(first, dest); e != nil {
			return e
		}
	}
	test := exec.Command(first, "--version")
	if e = test.Run(); e == nil || test.ProcessState == nil || test.ProcessState.ExitCode() != 125 {
		return errors.New("runtime sentinel failed its self-test")
	}
	file := filepath.Join(dir, "attempts.log")
	b, e := os.ReadFile(file)
	if e != nil || !strings.HasSuffix(strings.TrimSpace(string(b)), " node") {
		return errors.New("sentinel did not record execution")
	}
	if e = os.Truncate(file, 0); e != nil {
		return e
	}
	return json.NewEncoder(out).Encode(map[string]any{"sentinels": programs, "preinstalled": existing})
}
func check(dir string, out io.Writer) error {
	b, e := os.ReadFile(filepath.Join(dir, "attempts.log"))
	if e != nil {
		return e
	}
	if len(b) != 0 {
		return fmt.Errorf("retired project runtime detected: %s", b)
	}
	for _, n := range programs {
		got, e := exec.LookPath(n)
		if e != nil {
			return e
		}
		info, e := os.Stat(got)
		if e != nil {
			return e
		}
		expected, e := os.Stat(filepath.Join(dir, binary(n)))
		if e != nil || !os.SameFile(info, expected) {
			return fmt.Errorf("sentinel for %s was shadowed by %s", n, got)
		}
	}
	return json.NewEncoder(out).Encode(map[string]int{"protected": len(programs), "attempts": 0})
}

// Inside containers put the sentinels on the container's own filesystem.
// Wrap the complete operation, including nested commands whose exit statuses
// the caller may ignore. Diagnostics never enter the child's output stream.
func runGuarded(args []string) error {
	if len(args) == 0 || args[0] == "" {
		return errors.New("guard run needs a command")
	}
	tmp, err := os.MkdirTemp("", "dzc-guard-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	dir := filepath.Join(tmp, "bin")
	if err = install(dir, os.Stderr); err != nil {
		return err
	}
	path := os.Getenv("PATH")
	if err = os.Setenv("PATH", dir+string(os.PathListSeparator)+path); err != nil {
		return err
	}
	defer os.Setenv("PATH", path)
	cmd := exec.Command(args[0], args[1:]...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	return errors.Join(cmd.Run(), check(dir, os.Stderr))
}

var removed = regexp.MustCompile(`(?i)(^|/)([^/]*\.(py|pyc|pyw|pyo|mjs|cjs|ts|tsx)|package(-lock)?\.json|pnpm-(lock|workspace)\.yaml|yarn\.lock|requirements[^/]*\.txt|pyproject\.toml|Pipfile|\.npmrc)$`)
var retired = regexp.MustCompile(`(?im)(?:^|[/\\\x22'\s$(|&;])(?:python(?:[23](?:\.[0-9]+)?)?|pip[23]?|node(?:js)?|npx|pnpm|npm|corepack|tauri|deno|bun)(?:\.exe|\.cmd)?(?:\s+(?:-|[./$a-z0-9_])|[\x22'](?:\)|\s*,)|\s*$)|\.(?:py|mjs)\b|setup-(?:node|python)@|pnpm/action-setup|[p]npm-lock\.yaml|tauri-winres|@tauri-apps/cli`)

// Source identifiers such as “node” are common in UI code. Inspect strings
// in compiled sources, and the entire command in interpreters and manifests.
// Strip only the checked legacy values, not the rest of an assertion line.
func forbidden(name, line string) bool {
	switch filepath.Ext(name) {
	case ".rs", ".swift", ".go":
		if !strings.ContainsAny(line, "\"\u0060'") && !strings.Contains(line, ".py") && !strings.Contains(line, ".mjs") {
			return false
		}
	}
	switch name {
	case "crates/dzc-cli/src/cli/shell.rs":
		line = strings.ReplaceAll(line, `!script.contains("python")`, "")
	case "tools/internal/acceptance/cli_picker.go":
		line = strings.ReplaceAll(line, `!strings.Contains(strings.ToLower(script), "python")`, "")
	case "tools/internal/standalone/smoke.go":
		line = strings.ReplaceAll(line, `bytes.Contains(script, []byte("dzc-integrations.py"))`, "")
	case "tools/internal/standalone/archive_test.go":
		line = strings.ReplaceAll(line, `"integrations/old.py", "python.exe", "requirements.txt", "node"`, "")
	case "crates/dzc-core/src/infrastructure/repository/capture_settings.rs":
		line = strings.ReplaceAll(line, "'tauri'", "")
	case "crates/dzc-platform/src/wayland/gnome_extension.rs":
		line = strings.ReplaceAll(line, `b"tauri"`, "")
	case "tools/internal/signing/signing_test.go", "frontends/dzc-surface/cmd/dzc-desktop/update_install_test.go":
		line = strings.ReplaceAll(line, "untrusted comment: signature from tauri secret key", "")
	}
	return retired.MatchString(line)
}

func audit(root string) error {
	c := exec.Command("git", "ls-files", "-z")
	c.Dir = root
	data, e := c.Output()
	if e != nil {
		return e
	}
	var violations []string
	count := 0
	for _, name := range strings.Split(string(data), "\x00") {
		if name == "" {
			continue
		}
		if removed.MatchString(name) {
			violations = append(violations, name)
			continue
		}
		if strings.HasSuffix(name, ".js") && name != "integrations/gnome-shell/dezirclip@qiyuanhuakai.github.io/extension.js" {
			violations = append(violations, name)
		}
		if name == "tools/internal/guard/guard.go" || name == "tools/internal/guard/guard_test.go" {
			continue
		}
		ext := filepath.Ext(name)
		switch ext {
		case ".gjs", ".js", ".yaml", ".yml", ".sh", ".ps1", ".bat", ".cmd", ".Dockerfile", ".nsi", ".toml", ".lock", ".go", ".rs", ".swift":
		default:
			if !strings.Contains(filepath.Base(name), "Dockerfile") {
				continue
			}
		}
		b, e := os.ReadFile(filepath.Join(root, name))
		if e != nil {
			return e
		}
		count++
		for i, line := range strings.Split(string(b), "\n") {
			v := strings.TrimSpace(line)
			if strings.HasPrefix(v, "//") || strings.HasPrefix(v, "# ") || strings.HasPrefix(v, ";") {
				continue
			}
			if forbidden(name, v) {
				violations = append(violations, fmt.Sprintf("%s:%d", name, i+1))
			}
		}
	}
	if len(violations) > 0 {
		return fmt.Errorf("check retired dependencies at %s", strings.Join(violations, ", "))
	}
	return json.NewEncoder(os.Stdout).Encode(map[string]int{"checked_sources": count, "retired_dependencies": 0})
}
func Command(root string, args []string) error {
	if len(args) > 0 && args[0] == "run" {
		return runGuarded(args[1:])
	}
	if len(args) == 1 && args[0] == "audit" {
		return audit(root)
	}
	if len(args) == 2 {
		switch args[0] {
		case "install":
			return install(args[1], os.Stdout)
		case "check":
			return check(args[1], os.Stdout)
		}
	}
	return errors.New("guard install DIR | check DIR | audit | run COMMAND [ARGS...]")
}
