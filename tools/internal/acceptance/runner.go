// Package acceptance drives the real binaries using disposable profiles.
// Each scenario owns its children, environment, timeout and machine result.
package acceptance

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/MoeForge/moego/json"
	"github.com/qiyuanhuakai/dezirclip/tools/internal/version"
)

type scenario struct {
	group, name, platform string
	minutes               int
	run                   func(*suite) error
}
type suite struct {
	context.Context
	root, bin, version string
}
type result struct {
	Scenario string `json:"scenario"`
	Status   string `json:"status"`
	Duration int64  `json:"elapsed_ms"`
	Reason   string `json:"reason,omitempty"`
}
type report struct {
	Platform string   `json:"platform"`
	Arch     string   `json:"arch"`
	Group    string   `json:"group"`
	Cases    []result `json:"cases"`
	Passed   int      `json:"passed"`
	Failed   int      `json:"failed"`
	Skipped  int      `json:"skipped"`
	Missing  int      `json:"missing"`
}

var missing = errors.New("environment unavailable")

func require(programs ...string) error {
	for _, p := range programs {
		if _, err := exec.LookPath(p); err != nil {
			return fmt.Errorf("%w: %s", missing, p)
		}
	}
	return nil
}
func suffix(s string) string {
	if runtime.GOOS == "windows" {
		return s + ".exe"
	}
	return s
}
func (s *suite) binary(name string) string { return filepath.Join(s.bin, suffix(name)) }
func (s *suite) command(dir string, env []string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(s, args[0], args[1:]...)
	cmd.Dir = dir
	if env != nil {
		cmd.Env = env
	}
	cmd.WaitDelay = 3 * time.Second
	tree(cmd)
	return cmd
}

func (s *suite) invoke(dir string, env []string, args ...string) error {
	cmd := s.command(dir, env, args...)
	cmd.Stdout = os.Stderr
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("%s: %w", filepath.Base(args[0]), err)
	}
	return nil
}

func (s *suite) unit(dir string, cmd ...string) error {
	return s.invoke(filepath.Join(s.root, dir), nil, cmd...)
}
func scenarios() []scenario {
	list := []scenario{
		{"unit", "generate", "", 3, func(s *suite) error {
			exe, err := os.Executable()
			if err != nil {
				return err
			}
			return s.unit("", exe, "generate", "--check")
		}},
		{"unit", "delayed-wheel", "", 10, delayedWheel},
		{"unit", "go-tools", "", 10, goTests("tools")},
		{"unit", "go-client", "", 6, goTests("clients/go")},
		{"unit", "go-desktop", "", 12, controllerTests},
		{"unit", "rust", "", 30, func(s *suite) error { return s.unit("", "cargo", "test", "--locked", "--workspace") }},
		{"desktop", "offline-preview", "", 5, preview},
		{"integration", "cli-history", "", 3, cliCase(cliHistory)},
		{"integration", "cli-backup", "", 3, cliCase(cliBackup)},
		{"integration", "cli-capabilities", "", 3, cliCase(cliCapabilities)},
		{"integration", "cli-mcp", "", 5, cliCase(cliMCP)},
		{"integration", "cli-picker", "", 5, cliCase(cliPicker)},
		{"integration", "headless", "", 5, headless},
		{"integration", "service-library", "", 8, library},
		{"integration", "service-lease", "", 2, captureLease},
		{"integration", "service-interop", "", 4, protocolPeers},
		{"integration", "media", "", 2, mediaPreview},
		{"integration", "service-lifecycle", "", 5, cliCase(hostLifecycle)},
		{"integration", "service-clients", "", 4, cliCase(hostClients)},
	}
	return append(list, platformScenarios()...)
}
func goTests(dir string) func(*suite) error {
	return func(s *suite) error { return s.unit(dir, "go", "test", "-mod=readonly", "./...") }
}

var privateSession func(*suite, []string) error
var terminalChild func([]string) error

func Command(root string, args []string) error {
	if len(args) > 0 && args[0] == "terminal-child" && terminalChild != nil {
		return terminalChild(args[1:])
	}
	if len(args) > 0 && args[0] == "private-session" && privateSession != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
		defer cancel()
		return privateSession(&suite{Context: ctx, root: root}, args[1:])
	}
	if len(args) < 1 || !slices.Contains([]string{"desktop", "integration", "unit"}, args[0]) {
		return errors.New("expected test desktop, integration or unit")
	}
	fs := flag.NewFlagSet("test", flag.ContinueOnError)
	filter := fs.String("scenario", "", "comma-separated scenario names")
	platform := fs.String("platform", runtime.GOOS, "test system")
	dir := fs.String("desktop-dir", filepath.Join(root, "target", "debug"), "matching desktop, CLI and Service directory")
	out := fs.String("report", "", "also save machine-readable results")
	list := fs.Bool("list", false, "list available cases without executing them")
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}
	if fs.NArg() != 0 || *dir == "" || *platform != runtime.GOOS {
		return fmt.Errorf("expected options for this platform (%s)", runtime.GOOS)
	}
	bin, err := filepath.Abs(*dir)
	if err != nil {
		return err
	}
	v, err := version.Run(root, "", false)
	if err != nil {
		return err
	}
	cases := scenarios()
	var selected []string
	if *filter != "" {
		for _, id := range strings.Split(*filter, ",") {
			if slices.Contains(selected, id) || !slices.ContainsFunc(cases, func(c scenario) bool { return c.group == args[0] && c.name == id }) {
				return fmt.Errorf("unknown or duplicate %s scenario %q", args[0], id)
			}
			selected = append(selected, id)
		}
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	r := report{Platform: runtime.GOOS, Arch: runtime.GOARCH, Group: args[0]}
	for _, c := range cases {
		if c.group != r.Group {
			continue
		}
		item := result{Scenario: c.name}
		switch {
		case *list:
			item.Status = "available"
		case len(selected) != 0 && !slices.Contains(selected, c.name):
			item.Status, item.Reason = "skipped", "not selected"
			r.Skipped++
		case c.platform != "" && c.platform != runtime.GOOS:
			item.Status, item.Reason = "skipped", "requires "+c.platform
			r.Skipped++
		default:
			fmt.Fprintln(os.Stderr, "Running", c.name)
			start := time.Now()
			child, cancel := context.WithTimeout(ctx, time.Duration(c.minutes)*time.Minute)
			err := c.run(&suite{child, root, bin, v.Version})
			if child.Err() != nil {
				err = child.Err()
			}
			cancel()
			item.Duration = time.Since(start).Milliseconds()
			if err == nil {
				r.Passed++
				item.Status = "passed"
			} else {
				item.Reason = err.Error()
				if errors.Is(err, missing) {
					item.Status = "missing"
					r.Missing++
				} else {
					item.Status = "failed"
					r.Failed++
				}
				fmt.Fprintln(os.Stderr, c.name, err)
			}
		}
		r.Cases = append(r.Cases, item)
		if ctx.Err() != nil {
			break
		}
	}
	data, err := json.Marshal(r)
	if err != nil {
		return err
	}
	data = append(data, '\n')
	if _, err = os.Stdout.Write(data); err != nil {
		return err
	}
	if *out != "" {
		if err = os.WriteFile(*out, data, 0600); err != nil {
			return err
		}
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if !*list && (r.Missing+r.Failed > 0 || r.Passed == 0) {
		return errors.New("acceptance did not complete successfully")
	}
	return nil
}
