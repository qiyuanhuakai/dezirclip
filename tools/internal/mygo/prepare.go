// Package mygo builds a private replacement module from reviewed edits.
// Neither the downloaded dependency nor the application's go.mod is patched.
package mygo

import (
	"bytes"
	"crypto/sha256"
	_ "embed"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/MoeForge/moego/json"
	"golang.org/x/mod/modfile"
)

//go:embed edits.json
var edits []byte

const frontend = "frontends/dzc-surface"
const buildInfo = frontend + "/internal/buildinfo"
const moduleName = "github.com/egoist/mygo"
const relativePointer = "internal/linux/dezirclip_relative_pointer.go"

type replacement struct{ Before, After string }
type change struct {
	Path, Input, Output string
	Edits               []replacement
}
type plan struct {
	ID    string
	Files []change
}
type toolkit struct {
	ID, Module, Version string
	Sum                 string   `json:"module_sum"`
	GoModSum            string   `json:"module_go_mod_sum"`
	Files               []string `json:"changed_files"`
}
type Prepared struct {
	work     string
	Upstream string            `json:"upstream"`
	Patched  string            `json:"patchedModule"`
	Modfile  string            `json:"modfile"`
	Outputs  map[string]string `json:"outputs"`
}

// Close removes only the private tree allocated by Prepare. Neither the
// downloaded module nor other outputs are owned by this value.
func (p *Prepared) Close() error {
	if p.work == "" {
		return nil
	}
	if err := os.RemoveAll(p.work); err != nil {
		return err
	}
	p.work = ""
	return nil
}

func digest(b []byte) string { return fmt.Sprintf("%x", sha256.Sum256(b)) }
func (c change) apply(input []byte) ([]byte, error) {
	if digest(input) != c.Input {
		return nil, fmt.Errorf("unreviewed source %s", c.Path)
	}
	text := string(input)
	for i, e := range c.Edits {
		if e.Before == "" || strings.Count(text, e.Before) != 1 {
			return nil, fmt.Errorf("%s edit %d: expected exactly one match", c.Path, i+1)
		}
		text = strings.Replace(text, e.Before, e.After, 1)
	}
	data := []byte(text)
	if digest(data) != c.Output {
		return nil, fmt.Errorf("unexpected patch output for %s", c.Path)
	}
	return data, nil
}

func review(root string) (toolkit, plan, error) {
	var t toolkit
	var p plan
	read := func(name string) ([]byte, error) { return os.ReadFile(filepath.Join(root, name)) }
	b, err := read(buildInfo + "/mygo-toolkit.json")
	if err != nil {
		return t, p, err
	}
	if err = json.Unmarshal(b, &t); err != nil {
		return t, p, err
	}
	if err = json.Unmarshal(edits, &p); err != nil {
		return t, p, err
	}
	if t.ID == "" || t.ID != p.ID || t.Module != moduleName || len(t.Files) == 0 || len(t.Files) != len(p.Files) {
		return t, p, fmt.Errorf("unexpected toolkit identity or file count")
	}
	seen := map[string]bool{}
	for i, f := range p.Files {
		if t.Files[i] != f.Path || !fs.ValidPath(f.Path) || strings.Contains(f.Path, "\\") || seen[f.Path] || len(f.Output) != 64 {
			return t, p, fmt.Errorf("unexpected toolkit file %s", f.Path)
		}
		if f.Path != relativePointer && (len(f.Input) != 64 || len(f.Edits) == 0) {
			return t, p, fmt.Errorf("missing source digest or edits for %s", f.Path)
		}
		seen[f.Path] = true
	}
	b, err = read(frontend + "/go.mod")
	if err != nil {
		return t, p, err
	}
	m, err := modfile.Parse("go.mod", b, nil)
	if err != nil {
		return t, p, err
	}
	found := false
	for _, r := range m.Require {
		if r.Mod.Path == moduleName && r.Mod.Version == t.Version {
			found = true
		}
	}
	for _, r := range m.Replace {
		if r.Old.Path == moduleName {
			return t, p, fmt.Errorf("unreviewed MyGo module replacement")
		}
	}
	if !found {
		return t, p, fmt.Errorf("expected %s %s", moduleName, t.Version)
	}
	if m.Go == nil || m.Go.Version != "1.27.3" {
		return t, p, fmt.Errorf("unexpected frontend Go version")
	}
	b, err = read(frontend + "/go.sum")
	if err != nil {
		return t, p, err
	}
	sums := "\n" + strings.ReplaceAll(string(b), "\r\n", "\n") + "\n"
	for _, line := range []string{t.Version + " " + t.Sum, t.Version + "/go.mod " + t.GoModSum} {
		if !strings.Contains(sums, "\n"+moduleName+" "+line+"\n") {
			return t, p, fmt.Errorf("module checksum differs from toolkit manifest")
		}
	}
	return t, p, nil
}

func tree(dir string) (map[string]string, error) {
	hashes := map[string]string{}
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		if !d.Type().IsRegular() {
			return fmt.Errorf("nonregular module input %s", path)
		}
		rel, err := filepath.Rel(dir, path)
		if err != nil {
			return err
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		hashes[filepath.ToSlash(rel)] = digest(b)
		return nil
	})
	return hashes, err
}

// Snapshot also covers untouched dependencies and the temporary replacement
// manifest. The Go proof uses path-sorted maps, independent of host locale.
type Snapshot struct {
	Upstream string `json:"upstream_tree_sha256"`
	Patched  string `json:"patched_tree_sha256"`
	Count    int    `json:"file_count"`
	Mod, Sum string
}

func (p Prepared) Snapshot() (Snapshot, error) {
	var s Snapshot
	for _, part := range []struct {
		path string
		dst  *string
	}{{p.Upstream, &s.Upstream}, {p.Patched, &s.Patched}} {
		files, err := tree(part.path)
		if err != nil {
			return s, err
		}
		s.Count = len(files)
		b, err := json.Marshal(files)
		if err != nil {
			return s, err
		}
		*part.dst = digest(b)
	}
	for _, part := range []struct {
		path string
		dst  *string
	}{{p.Modfile, &s.Mod}, {filepath.Join(filepath.Dir(p.Modfile), "surface.sum"), &s.Sum}} {
		b, err := os.ReadFile(part.path)
		if err != nil {
			return s, err
		}
		*part.dst = digest(b)
	}
	return s, nil
}

func patchCopy(root, source, dest string, p plan) (map[string]string, error) {
	expected, err := tree(source)
	if err != nil {
		return nil, err
	}
	if _, exists := expected[relativePointer]; exists {
		return nil, fmt.Errorf("unexpected upstream pointer adapter")
	}
	if err = os.Mkdir(dest, 0755); err != nil {
		return nil, err
	}
	if err = os.CopyFS(dest, os.DirFS(source)); err != nil {
		return nil, err
	}
	outputs := map[string]string{}
	for _, f := range p.Files {
		path := filepath.Join(dest, f.Path)
		var data []byte
		if f.Path == relativePointer {
			data, err = os.ReadFile(filepath.Join(root, buildInfo, "patches/wayland-relative-pointer.go.in"))
			if err != nil {
				return nil, err
			}
			data = bytes.ReplaceAll(data, []byte("\r\n"), []byte("\n"))
			if digest(data) != f.Output {
				return nil, fmt.Errorf("unreviewed relative pointer adapter")
			}
		} else {
			b, err := os.ReadFile(path)
			if err != nil {
				return nil, err
			}
			data, err = f.apply(b)
			if err != nil {
				return nil, err
			}
		}
		if err = os.WriteFile(path, data, 0644); err != nil {
			return nil, err
		}
		expected[f.Path] = f.Output
		outputs[f.Path] = f.Output
	}
	actual, err := tree(dest)
	if err != nil {
		return nil, err
	}
	if !maps.Equal(actual, expected) {
		return nil, fmt.Errorf("unexpected changes while preparing isolated MyGo module")
	}
	return outputs, nil
}

func Prepare(root, out string) (Prepared, error) {
	var result Prepared
	t, p, err := review(root)
	if err != nil {
		return result, err
	}
	goTool := os.Getenv("DZC_GO")
	if goTool == "" {
		goTool = "go"
	}
	dir := filepath.Join(root, frontend)
	run := func(args ...string) ([]byte, error) {
		cmd := exec.Command(goTool, args...)
		cmd.Dir = dir
		cmd.Env = append(cmd.Environ(), "GOWORK=off", "GOFLAGS=", "GOTOOLCHAIN=local")
		cmd.Stderr = os.Stderr
		b, e := cmd.Output()
		if e != nil {
			return nil, fmt.Errorf("go %s: %w", strings.Join(args, " "), e)
		}
		return b, nil
	}
	src, err := run("mod", "download", "-json", moduleName+"@"+t.Version)
	if err != nil {
		return result, err
	}
	var mod struct{ Path, Version, Sum, GoModSum, Dir, Error string }
	if err = json.Unmarshal(src, &mod); err != nil {
		return result, err
	}
	if mod.Path != t.Module || mod.Version != t.Version || mod.Sum != t.Sum || mod.GoModSum != t.GoModSum || !filepath.IsAbs(mod.Dir) || mod.Error != "" {
		return result, fmt.Errorf("download differs from reviewed MyGo module")
	}
	if _, err = run("mod", "verify"); err != nil {
		return result, err
	}
	parent, err := filepath.Abs(out)
	if err != nil {
		return result, err
	}
	tmp, err := os.MkdirTemp(parent, ".mygo-build-")
	if err != nil {
		return result, err
	}
	ok := false
	defer func() {
		if !ok {
			os.RemoveAll(tmp)
		}
	}()
	result.work = tmp
	result.Upstream = mod.Dir
	result.Patched = filepath.Join(tmp, "mygo")
	result.Outputs, err = patchCopy(root, mod.Dir, result.Patched, p)
	if err != nil {
		return result, err
	}
	for _, ext := range []string{"mod", "sum"} {
		b, e := os.ReadFile(filepath.Join(dir, "go."+ext))
		if e != nil {
			return result, e
		}
		if e = os.WriteFile(filepath.Join(tmp, "surface."+ext), b, 0644); e != nil {
			return result, e
		}
	}
	result.Modfile = filepath.Join(tmp, "surface.mod")
	_, err = run("mod", "edit", "-modfile="+result.Modfile, "-replace="+moduleName+"@"+t.Version+"="+result.Patched, "-replace=github.com/qiyuanhuakai/dezirclip/clients/go="+filepath.Join(root, "clients/go"))
	if err != nil {
		return result, err
	}
	ok = true
	return result, nil
}
