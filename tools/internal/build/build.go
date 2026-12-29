package build

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"github.com/MoeForge/moego/regexp"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/MoeForge/moego/json"
	"github.com/qiyuanhuakai/dezirclip/tools/internal/artifact"
	"github.com/qiyuanhuakai/dezirclip/tools/internal/generate"
	"github.com/qiyuanhuakai/dezirclip/tools/internal/mygo"
	"github.com/qiyuanhuakai/dezirclip/tools/internal/output"
	"github.com/qiyuanhuakai/dezirclip/tools/internal/version"
	"github.com/qiyuanhuakai/dezirclip/tools/internal/winicon"
)

const frontend = "frontends/dzc-surface"

type file struct {
	Path string `json:"path"`
	Hash string `json:"sha256"`
}
type checkout struct {
	revision, status string
	inputs           []file
}

func hash(data []byte) string { return fmt.Sprintf("%x", sha256.Sum256(data)) }

func capture(root, program string, args ...string) (string, error) {
	c := exec.Command(program, args...)
	c.Dir = root
	c.Stderr = os.Stderr
	b, err := c.Output()
	if err != nil {
		return "", fmt.Errorf("%s %v: %w", program, args, err)
	}
	return strings.TrimSpace(string(b)), nil
}
func compile(dir string, env []string, program string, args []string) error {
	cmd := exec.Command(program, args...)
	cmd.Dir = dir
	cmd.Env = append(cmd.Environ(), env...)
	cmd.Stderr = os.Stderr
	cmd.Stdout = os.Stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("%s build: %w", program, err)
	}
	return nil
}
func inspect(root string) (checkout, error) {
	var c checkout
	rev, err := capture(root, "git", "rev-parse", "HEAD")
	if err != nil {
		return c, err
	}
	if !regexp.MustCompile("^[a-f0-9]{40}$").MatchString(rev) {
		return c, fmt.Errorf("unresolved checkout revision")
	}
	if v := os.Getenv("DZC_BUILD_REVISION"); v != "" && !strings.EqualFold(v, rev) {
		return c, fmt.Errorf("DZC_BUILD_REVISION differs from checkout")
	}
	status, err := capture(root, "git", "status", "--porcelain=v1", "--untracked-files=normal")
	if err != nil {
		return c, err
	}
	c.revision, c.status = rev, status
	paths, err := capture(root, "git", "ls-files", "-z", "--cached", "--others", "--exclude-standard", "--", frontend, "clients/go", "design", "Cargo.toml", "Cargo.lock", "packaging/desktop.json", "packaging/icons/icon.ico", "tools", "protocol", "assets/catalogs", "crates", "build")
	if err != nil {
		return c, err
	}
	for _, path := range strings.Split(paths, "\x00") {
		if path == "" {
			continue
		}
		b, e := os.ReadFile(filepath.Join(root, path))
		if e != nil {
			return c, e
		}
		c.inputs = append(c.inputs, file{path, hash(b)})
	}
	if len(c.inputs) == 0 {
		return c, fmt.Errorf("no tracked build inputs")
	}
	return c, nil
}

func readJSON(root, path string, dst any) error {
	b, err := os.ReadFile(filepath.Join(root, path))
	if err != nil {
		return err
	}
	if err = json.Unmarshal(b, dst); err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	return nil
}

func verifyIdentity(data []byte, want expected, component string, toolkit map[string]any) error {
	var actual struct {
		Component string                      `json:"component"`
		Protocol  struct{ Major, Minor *int } `json:"protocol_version"`
		MyGo      string                      `json:"mygo_version"`
		Source    string                      `json:"mygo_source_revision"`
	}
	var got expected
	if err := json.Unmarshal(data, &actual); err != nil {
		return err
	}
	if err := json.Unmarshal(data, &got); err != nil {
		return err
	}
	if component == "mygo-desktop" {
		if actual.MyGo != toolkit["version"] || actual.Source != toolkit["source_revision"] {
			return fmt.Errorf("unexpected MyGo runtime")
		}
	} else {
		want.Patch = ""
	}
	p := actual.Protocol
	if actual.Component != component || got != want || p.Major == nil || p.Minor == nil || *p.Major != 1 || *p.Minor != 0 {
		return fmt.Errorf("%s build identity mismatch: got %+v, expected %+v", component, got, want)
	}
	return nil
}

func probe(path, component string, want expected, toolkit map[string]any) (json.RawMessage, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	args := []string{"--build-info"}
	if component == "cli" {
		args = []string{"build-info", "--json"}
	}
	cmd := exec.CommandContext(ctx, path, args...)
	cmd.Stderr = os.Stderr
	b, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("%s identity: %w", component, err)
	}
	return b, verifyIdentity(b, want, component, toolkit)
}

func (t target) compileDesktop(root, goTool string, args []string) (err error) {
	dir := filepath.Join(root, frontend)
	if t.os == "windows" {
		res := filepath.Join(dir, "cmd/dzc-desktop/dzc_icon_windows_"+t.arch+".syso")
		if err = winicon.Write(root, t.arch, res); err != nil {
			return err
		}
		defer func() { err = errors.Join(err, os.Remove(res)) }()
	}
	return compile(dir, t.env(), goTool, args)
}

func Run(root string, opts Options) (map[string]any, error) {
	host, err := capture(root, "rustc", "--print", "host-tuple")
	if err != nil {
		return nil, err
	}
	if opts.Target == "" {
		opts.Target = host
	}
	t, err := resolve(opts.Target)
	if err != nil {
		return nil, err
	}
	v, err := version.Run(root, "", false)
	if err != nil {
		return nil, err
	}
	initial, err := inspect(root)
	if err != nil {
		return nil, err
	}
	state := "verified_checkout"
	if initial.status != "" {
		state = "modified_checkout"
	}
	e := expected{Version: v.Version, Revision: initial.revision, ID: v.Version + "@" + initial.revision, State: state, Target: t.triple}
	if !opts.HelpersOnly {
		if _, err = generate.Run(root, "", generate.Options{Check: true}); err != nil {
			return nil, err
		}
	}
	if opts.UseHelpers && (opts.HelpersOnly || opts.Debug || t.os != "linux" || t.triple != host || os.Getenv("DZC_APPIMAGE_BUILDER") == "") {
		return nil, fmt.Errorf("prebuilt companions are only accepted from a matching Linux release SDK")
	}
	if !opts.UseHelpers {
		if err := compile(root, nil, "cargo", t.cargo(opts.Debug)); err != nil {
			return nil, err
		}
	}
	meta, err := capture(root, "cargo", "metadata", "--no-deps", "--locked", "--format-version", "1")
	if err != nil {
		return nil, err
	}
	var paths struct {
		Output string `json:"target_directory"`
	}
	if err = json.Unmarshal([]byte(meta), &paths); err != nil || !filepath.IsAbs(paths.Output) {
		return nil, fmt.Errorf("invalid Cargo output directory")
	}
	profile := "release"
	if opts.Debug {
		profile = "debug"
	}
	bin := filepath.Join(paths.Output, t.triple, profile)
	result := map[string]any{"target": t.triple, "rust": bin, "revision": initial.revision, "source_state": state, "version": v.Version}
	machine, err := artifact.Parse(t.triple)
	if err != nil {
		return nil, err
	}
	lib, err := os.ReadFile(filepath.Join(bin, machine.Module()))
	if err != nil {
		return nil, err
	}
	if err = machine.CheckModule(lib, e.Version, e.Revision); err != nil {
		return nil, err
	}
	module := output.File{Name: machine.Module(), Data: lib, Executable: true}
	result["native_module"] = module.Name
	result["native_module_sha256"] = hash(lib)
	files := []output.File{module}
	if t.os != "darwin" {
		for _, part := range []struct{ name, kind string }{{"dzc", "cli"}, {"dzc-service", "service"}} {
			name := part.name + t.ext
			path := filepath.Join(bin, name)
			if host == t.triple {
				if _, err = probe(path, part.kind, e, nil); err != nil {
					return nil, err
				}
			}
			if !opts.HelpersOnly {
				b, err := os.ReadFile(path)
				if err != nil {
					return nil, err
				}
				files = append(files, output.File{Name: name, Data: b, Executable: true})
			}
		}
	}
	if opts.HelpersOnly {
		return result, nil
	}
	out := filepath.Join(root, "artifacts", "dzc-desktop", t.triple)
	if err = os.MkdirAll(out, 0755); err != nil {
		return nil, err
	}
	built, err := desktop(root, out, t, e, initial, module, host == t.triple)
	if err != nil {
		return nil, err
	}
	if err = output.Apply(out, append(files, built...), false); err != nil {
		return nil, err
	}
	result["desktop"] = filepath.Join(out, built[0].Name)
	result["proof"] = filepath.Join(out, built[1].Name)
	result["native_identity_checked"] = host == t.triple
	return result, nil
}

func desktop(root, out string, t target, e expected, initial checkout, module output.File, native bool) (files []output.File, err error) {
	goTool := os.Getenv("DZC_GO")
	if goTool == "" {
		goTool = "go"
	}
	toolchain, err := capture(filepath.Join(root, "tools"), goTool, "version")
	if err != nil {
		return nil, err
	}
	if !strings.HasPrefix(toolchain, "go version go1.27.3 ") {
		return nil, fmt.Errorf("expected Go 1.27.3, got %s", toolchain)
	}
	var cfg struct {
		Plugins struct{ Updater struct{ Pubkey string } }
	}
	if err = readJSON(root, "packaging/desktop.json", &cfg); err != nil {
		return nil, err
	}
	key := cfg.Plugins.Updater.Pubkey
	if key == "" || strings.ContainsAny(key, " \t\r\n") {
		return nil, fmt.Errorf("invalid updater public key")
	}
	var toolkit map[string]any
	if err = readJSON(root, frontend+"/internal/buildinfo/mygo-toolkit.json", &toolkit); err != nil {
		return nil, err
	}
	e.Patch, _ = toolkit["id"].(string)
	patch, err := mygo.Prepare(root, out)
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, patch.Close()) }()
	before, err := patch.Snapshot()
	if err != nil {
		return nil, err
	}
	name := "dzc-desktop" + t.ext
	dest := filepath.Join(out, name)
	tmp := filepath.Join(filepath.Dir(patch.Modfile), name)
	defer os.Remove(tmp)
	args := t.desktopArgs(e, key, patch.Modfile, tmp)
	if err = t.compileDesktop(root, goTool, args); err != nil {
		return nil, err
	}
	var info json.RawMessage
	verification := "cross_target_not_executed"
	if native {
		info, err = probe(tmp, "mygo-desktop", e, toolkit)
		if err != nil {
			return nil, err
		}
		modulePath := filepath.Join(filepath.Dir(tmp), module.Name)
		if err = os.WriteFile(modulePath, module.Data, 0755); err != nil {
			return nil, err
		}
		defer os.Remove(modulePath)
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		if b, err := exec.CommandContext(ctx, tmp, "--native-tools-check").CombinedOutput(); err != nil {
			return nil, fmt.Errorf("offline module probe: %w: %s", err, b)
		}
		verification = "executed_native_build_info"
	}
	after, err := patch.Snapshot()
	if err != nil {
		return nil, err
	}
	if before != after {
		return nil, fmt.Errorf("MyGo inputs changed during build")
	}
	end, err := inspect(root)
	if err != nil {
		return nil, err
	}
	if end.revision != initial.revision || end.status != initial.status || !slices.Equal(initial.inputs, end.inputs) {
		return nil, fmt.Errorf("checkout changed during build")
	}
	data, err := os.ReadFile(tmp)
	if err != nil {
		return nil, err
	}
	toolkit["upstream_tree_sha256"] = before.Upstream
	toolkit["patched_tree_sha256"] = before.Patched
	toolkit["tree_format"] = "sorted-path-map-v1"
	toolkit["file_count"] = before.Count
	proof := map[string]any{
		"schema_version": 1, "kind": "mygo-desktop-build", "created_at": time.Now().UTC().Format(time.RFC3339Nano),
		"executable": dest, "sha256": hash(data), "expected": e, "build_info": info,
		"identity_verification": verification, "toolchain": toolchain, "command": append([]string{goTool}, args...),
		"inputs": initial.inputs, "toolkit_patch": toolkit,
		"native_tools": map[string]any{"file": module.Name, "sha256": hash(module.Data), "abi": 1, "executed": native},
	}
	b, err := json.MarshalIndent(proof, "", "  ")
	if err != nil {
		return nil, err
	}
	return []output.File{{Name: name, Data: data, Executable: true}, {Name: name + ".proof.json", Data: append(b, '\n')}}, nil
}

// VerifyDesktop binds a staged executable and its native module to the same
// verified checkout. A cross build cannot claim a native execution.
func VerifyDesktop(root, dir, version, revision string, t artifact.Target) error {
	var proof struct {
		Schema                   int `json:"schema_version"`
		Kind, Executable, SHA256 string
		Mode                     string `json:"identity_verification"`
		Expected                 expected
		BuildInfo                json.RawMessage `json:"build_info"`
		Native                   struct {
			File, SHA256 string
			ABI          int
			Executed     bool
		} `json:"native_tools"`
		Command []string
	}
	exe := filepath.Join(dir, "dzc-desktop"+t.Exe())
	b, e := os.ReadFile(exe + ".proof.json")
	if e != nil {
		return e
	}
	if e = json.Unmarshal(b, &proof); e != nil {
		return e
	}
	var toolkit map[string]any
	if e = readJSON(root, frontend+"/internal/buildinfo/mygo-toolkit.json", &toolkit); e != nil {
		return e
	}
	desktop, e := os.ReadFile(exe)
	if e != nil {
		return e
	}
	if e = artifact.Machine(desktop, t); e != nil {
		return e
	}
	if e = artifact.CheckRevision(desktop, revision); e != nil {
		return e
	}
	mod, e := os.ReadFile(filepath.Join(dir, t.Module()))
	if e != nil {
		return e
	}
	if e = t.CheckModule(mod, version, revision); e != nil {
		return e
	}
	want := expected{Version: version, ID: version + "@" + revision, State: "verified_checkout", Revision: revision, Target: t.Triple(), Patch: fmt.Sprint(toolkit["id"])}
	if proof.Kind != "mygo-desktop-build" || proof.Schema != 1 || proof.Expected != want || want.Patch == "" ||
		filepath.Clean(proof.Executable) != filepath.Clean(exe) || hash(desktop) != proof.SHA256 ||
		proof.Native.File != t.Module() || proof.Native.ABI != 1 || proof.Native.SHA256 != hash(mod) || proof.Native.Executed != t.Native() ||
		!slices.Contains(proof.Command, "-tags=mygo_nodownload,mygo_noinspector") || !slices.Contains(proof.Command, "-trimpath") ||
		!strings.Contains(strings.Join(proof.Command, " "), "github.com/egoist/mygo.production=1") {
		return fmt.Errorf("desktop/module build proof does not match %s at %s", t, revision)
	}
	if !t.Native() {
		if proof.Mode != "cross_target_not_executed" || string(proof.BuildInfo) != "null" {
			return fmt.Errorf("foreign executable cannot claim native runtime verification")
		}
		return nil
	}
	if proof.Mode != "executed_native_build_info" {
		return fmt.Errorf("desktop has no native execution proof")
	}
	if err := verifyIdentity(proof.BuildInfo, want, "mygo-desktop", toolkit); err != nil {
		return err
	}
	if _, err := probe(exe, "mygo-desktop", want, toolkit); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	return exec.CommandContext(ctx, exe, "--native-tools-check").Run()
}
