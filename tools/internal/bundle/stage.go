// Package bundle stages the desktop and verifies the exact bytes delivered by
// each platform. Signing is separate; no packaging subprocess needs a key.
package bundle

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/MoeForge/moego/json"
	"github.com/qiyuanhuakai/dezirclip/tools/internal/artifact"
	"github.com/qiyuanhuakai/dezirclip/tools/internal/build"
	"github.com/qiyuanhuakai/dezirclip/tools/internal/standalone"
	"github.com/qiyuanhuakai/dezirclip/tools/internal/version"
)

const Product = "DezirClip-MyGo"

type job struct {
	root, source, stage, work, out, revision, nsis, layer string
	unicode                                               bool
	target                                                artifact.Target
	v                                                     version.Result
}

func Command(root string, args []string) (err error) {
	var name, tag string
	j := job{root: root}
	f := flag.NewFlagSet("package desktop", flag.ContinueOnError)
	f.StringVar(&name, "target", "", "desktop target")
	f.StringVar(&tag, "tag", "", "expected tag")
	f.StringVar(&j.revision, "revision", "", "full verified revision")
	f.StringVar(&j.out, "out", "", "new output directory")
	f.StringVar(&j.stage, "stage", "", "keep staged payload in a new directory")
	f.StringVar(&j.source, "from", "", "directory containing the desktop build and proof")
	f.StringVar(&j.nsis, "nsis-zip", os.Getenv("DZC_NSIS_ZIP"), "pinned NSIS archive")
	f.StringVar(&j.layer, "layer-shell", os.Getenv("DZC_MYGO_GTK4_LAYER_SHELL"), "directory containing built layer-shell library and license")
	f.BoolVar(&j.unicode, "unicode-fixture", false, "CI-only Unicode install directory")
	if err = f.Parse(args); err != nil {
		return err
	}
	if f.NArg() != 0 || !artifact.IsRevision(j.revision) {
		return errors.New("expected a full --revision and no positional arguments")
	}
	j.target, err = artifact.Parse(name)
	if err != nil {
		return err
	}
	if j.target.OS != runtime.GOOS || j.target.OS == "darwin" || j.target.OS == "linux" && !j.target.Native() {
		return errors.New("run on the target Windows or Linux host (macOS uses the app bundle builder)")
	}
	if j.unicode && (runtime.GOOS != "windows" || os.Getenv("GITHUB_ACTIONS") != "true" || os.Getenv("RUNNER_ENVIRONMENT") != "github-hosted") {
		return errors.New("Unicode fixture requires disposable hosted Windows")
	}
	j.v, err = version.Run(root, "", false)
	if err != nil {
		return err
	}
	if tag != "" && tag != "v"+j.v.Version || strings.Contains(j.v.Version, "+") {
		return errors.New("invalid package tag or version")
	}
	if j.source == "" {
		j.source = filepath.Join(root, "artifacts/dzc-desktop", j.target.Triple())
	}
	if j.out == "" {
		j.out = filepath.Join(root, "artifacts/dzc-desktop", j.target.Triple(), "packages")
	}
	j.work, err = os.MkdirTemp("", "dzc-desktop-")
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, os.RemoveAll(j.work)) }()
	if j.stage == "" {
		j.stage = filepath.Join(j.work, "stage")
	}
	for _, dir := range []*string{&j.source, &j.stage, &j.out} {
		*dir, err = filepath.Abs(*dir)
		if err != nil {
			return err
		}
	}
	if _, err := os.Lstat(j.out); !os.IsNotExist(err) {
		return errors.New("expected a new package output directory")
	}
	if err = j.prepare(); err != nil {
		return err
	}
	if err = os.MkdirAll(filepath.Dir(j.out), 0755); err != nil {
		return err
	}
	dest := j.out
	j.out, err = os.MkdirTemp(filepath.Dir(dest), ".package-")
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, os.RemoveAll(j.out)) }()
	if j.target.OS == "windows" {
		err = j.installer()
	} else {
		err = j.linux()
	}
	if err != nil {
		return err
	}
	// Publish only the finished packages to the unprivileged smoke container.
	if runtime.GOOS == "linux" {
		if err = os.Chmod(j.out, 0755); err != nil {
			return err
		}
	}
	if err = os.Rename(j.out, dest); err != nil {
		return err
	}
	fmt.Println(dest)
	return nil
}

func write(name string, b []byte, mode fs.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(name), 0755); err != nil {
		return err
	}
	f, err := os.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, mode)
	if err != nil {
		return err
	}
	_, err = f.Write(b)
	return errors.Join(err, f.Close())
}
func file(path string) ([]byte, error) {
	info, e := os.Lstat(path)
	if e != nil {
		return nil, e
	}
	if !info.Mode().IsRegular() || info.Size() > 512<<20 {
		return nil, fmt.Errorf("expected a regular payload: %s", filepath.Base(path))
	}
	return os.ReadFile(path)
}
func run(dir string, env []string, d time.Duration, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), d)
	defer cancel()
	c := exec.CommandContext(ctx, args[0], args[1:]...)
	c.Dir = dir
	c.Env = append(c.Environ(), env...)
	c.Stderr = os.Stderr
	c.WaitDelay = 3 * time.Second
	b, err := c.Output()
	if err != nil {
		if ctx.Err() != nil {
			return nil, fmt.Errorf("%s: %w", filepath.Base(args[0]), ctx.Err())
		}
		if len(b) > 2048 {
			b = b[len(b)-2048:]
		}
		return nil, fmt.Errorf("%s: %w: %s", filepath.Base(args[0]), err, b)
	}
	return b, nil
}
func (j job) prepare() error {
	t := j.target
	if err := build.VerifyDesktop(j.root, j.source, j.v.Version, j.revision, t); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(j.stage), 0755); err != nil {
		return err
	}
	if err := os.Mkdir(j.stage, 0755); err != nil {
		return err
	}
	for _, entry := range []struct{ name, role string }{
		{"dzc-desktop" + t.Exe(), "mygo-desktop"}, {"dzc" + t.Exe(), "cli"}, {"dzc-service" + t.Exe(), "service"}, {t.Module(), "native-tools"},
	} {
		src := filepath.Join(j.source, entry.name)
		data, err := file(src)
		if err != nil {
			return err
		}
		if err = artifact.Machine(data, t); err != nil {
			return err
		}
		if err = artifact.CheckRevision(data, j.revision); err != nil {
			return err
		}
		mode := fs.FileMode(0755)
		if entry.role == "native-tools" {
			mode = 0644
		}
		if err = write(filepath.Join(j.stage, entry.name), data, mode); err != nil {
			return err
		}
	}
	for _, resource := range standalone.SkillFiles() {
		data, e := file(filepath.Join(j.root, resource))
		if e != nil {
			return e
		}
		if e = write(filepath.Join(j.stage, resource), data, 0644); e != nil {
			return e
		}
	}
	if !t.Native() {
		return nil
	}
	for _, role := range []string{"cli", "service"} {
		cmd := []string{filepath.Join(j.stage, "dzc-service"+t.Exe()), "--build-info"}
		if role == "cli" {
			cmd = []string{filepath.Join(j.stage, "dzc"+t.Exe()), "build-info", "--json"}
		}
		b, e := run(j.work, nil, 20*time.Second, cmd...)
		if e != nil {
			return e
		}
		if e = artifact.CheckInfo(b, role, j.v.Version, j.revision, t); e != nil {
			return e
		}
	}
	return j.discover()
}
func (j job) discover() (err error) {
	cli := filepath.Join(j.stage, "dzc"+j.target.Exe())
	env := []string{"DEZIRCLIP_DB_PATH=" + filepath.Join(j.work, "discovery.db")}
	query := func(dst any, args ...string) error {
		out, err := run(j.work, env, 30*time.Second, append([]string{cli}, args...)...)
		if err != nil {
			return err
		}
		return json.Unmarshal(out, dst)
	}
	var paths struct {
		CLI     string `json:"cli_path"`
		Version string `json:"cli_version"`
		Skill   string `json:"skill_path"`
		Theme   string `json:"theme_skill_path"`
	}
	if err = query(&paths, "desktop-tools", "info"); err != nil {
		return err
	}
	if paths.CLI != cli || paths.Version != j.v.Version || paths.Skill != filepath.Join(j.stage, "skills", "dzc-cli") || paths.Theme != filepath.Join(j.stage, "skills", "dezirclip-theme") {
		return fmt.Errorf("incorrect CLI or guide discovery in staged %s", j.target)
	}
	var start struct {
		Mode    string
		Capture bool `json:"capture_owner"`
	}
	if err = query(&start, "service", "start", "--no-capture", "--json"); err != nil {
		return err
	}
	defer func() { _, e := run(j.work, env, 30*time.Second, cli, "service", "stop"); err = errors.Join(err, e) }()
	if start.Mode != "service" || start.Capture {
		return errors.New("unexpected service capture state")
	}
	var info struct {
		PID               int
		Instance, Version string
	}
	if err = query(&info, "service", "desktop-endpoint"); err != nil {
		return err
	}
	if info.PID <= 0 || info.Instance == "" || info.Version != j.v.Version {
		return errors.New("incorrect service endpoint")
	}
	return nil
}

func Members(dir string) ([]string, error) {
	var entries []string
	err := filepath.WalkDir(dir, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			return nil
		}
		name, err := filepath.Rel(dir, path)
		if err != nil {
			return err
		}
		if !entry.Type().IsRegular() || !filepath.IsLocal(name) {
			return fmt.Errorf("unsafe staged member %s", name)
		}
		entries = append(entries, filepath.ToSlash(name))
		return nil
	})
	slices.Sort(entries)
	return entries, err
}

// Compare verifies every staged byte. Extra files, if allowed, are checked
// separately as installer metadata or system-specific resources.
func Compare(stage, actual string, exact bool) error {
	expected, err := Members(stage)
	if err != nil {
		return err
	}
	if len(expected) == 0 {
		return errors.New("empty stage")
	}
	if exact {
		found, e := Members(actual)
		if e != nil {
			return e
		}
		if !slices.Equal(expected, found) {
			return errors.New("unexpected package file inventory")
		}
	}
	for _, n := range expected {
		want, err := artifact.HashFile(filepath.Join(stage, n))
		if err != nil {
			return err
		}
		path := filepath.Join(actual, n)
		info, err := os.Lstat(path)
		if err != nil || !info.Mode().IsRegular() {
			return fmt.Errorf("missing packaged %s", n)
		}
		got, err := artifact.HashFile(path)
		if err != nil {
			return err
		}
		if got != want {
			return fmt.Errorf("packaged file changed: %s", n)
		}
	}
	return nil
}
