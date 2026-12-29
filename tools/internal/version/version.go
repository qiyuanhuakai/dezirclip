// Package version treats workspace.package.version as the only version source.
package version

import (
	"bytes"
	"github.com/MoeForge/moego/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"github.com/MoeForge/moego/regexp"
	"slices"
	"strings"

	"github.com/pelletier/go-toml/v2"
	"github.com/qiyuanhuakai/dezirclip/tools/internal/output"
	"golang.org/x/mod/semver"
)

type Result struct {
	Version    string
	Deb        string
	RPMVersion string
	RPMRelease string
}

var release = regexp.MustCompile(`^([0-9]+\.[0-9]+\.[0-9]+)(?:-((?:alpha|beta|rc)\.[0-9]+|rc[0-9]+))?(?:\+.*)?$`)

func Parse(raw string) (Result, error) {
	v := strings.TrimPrefix(raw, "v")
	m := release.FindStringSubmatch(v)
	if m == nil || !semver.IsValid("v"+v) {
		return Result{}, fmt.Errorf("invalid or unsupported release version %q", raw)
	}
	r := Result{v, v, m[1], "1"}
	if m[2] != "" {
		r.RPMRelease = "0." + m[2]
		if !strings.HasPrefix(v, "0.2.") && !strings.HasPrefix(v, "0.3.") {
			r.Deb = strings.Replace(v, "-", "~", 1)
		}
	}
	return r, nil
}

type workspace struct {
	Workspace struct {
		Members []string
		Package struct{ Version string }
	}
}
type member struct {
	Package struct {
		Name    string
		Version struct{ Workspace bool }
	}
}
type lock struct {
	Package []struct{ Name, Version, Source string }
}

func inventory(root string, raw []byte) (Result, map[string]bool, error) {
	var manifest workspace
	if err := toml.Unmarshal(raw, &manifest); err != nil {
		return Result{}, nil, err
	}
	w := manifest.Workspace
	v, err := Parse(w.Package.Version)
	if err != nil || v.Version != w.Package.Version || len(w.Members) == 0 {
		return Result{}, nil, fmt.Errorf("invalid workspace version or members")
	}
	names := map[string]bool{}
	for _, dir := range w.Members {
		if !filepath.IsLocal(dir) {
			return Result{}, nil, fmt.Errorf("invalid member %q", dir)
		}
		data, err := os.ReadFile(filepath.Join(root, dir, "Cargo.toml"))
		if err != nil {
			return Result{}, nil, err
		}
		var m member
		if err := toml.Unmarshal(data, &m); err != nil {
			return Result{}, nil, fmt.Errorf("%s: %w", dir, err)
		}
		if m.Package.Name == "" || !m.Package.Version.Workspace || names[m.Package.Name] {
			return Result{}, nil, fmt.Errorf("duplicate or non-inheriting member %s", dir)
		}
		names[m.Package.Name] = true
	}
	return v, names, nil
}

// Parse TOML first, edit only the selected version strings, then reparse.
// This leaves comments, whitespace and same-name registry packages intact.
var tables = regexp.MustCompile(`(?m)^[ \t]*\[.*$`)
var versionLine = regexp.MustCompile(`(?m)^[ \t]*version[ \t]*=[ \t]*"([^"\r\n]+)"[ \t]*(?:#[^\n]*)?\r?$`)

func rewrite(raw []byte, names map[string]bool, old, next string) ([]byte, error) {
	var parsed lock
	if names != nil {
		if err := toml.Unmarshal(raw, &parsed); err != nil {
			return nil, err
		}
	}
	seen := map[string]bool{}
	tablesAt := tables.FindAllIndex(raw, -1)
	var buf bytes.Buffer
	pos, index := 0, 0
	for i, t := range tablesAt {
		header := strings.TrimSpace(strings.SplitN(string(raw[t[0]:t[1]]), "#", 2)[0])
		name := "workspace.package"
		if names == nil {
			if header != "[workspace.package]" {
				continue
			}
		} else {
			if header != "[[package]]" {
				continue
			}
			if index >= len(parsed.Package) {
				return nil, errors.New("unexpected lock table")
			}
			pkg := parsed.Package[index]
			index++
			name = pkg.Name
			if pkg.Source != "" || !names[name] {
				continue
			}
			if pkg.Version != old {
				return nil, fmt.Errorf("%s has version %s, expected %s", name, pkg.Version, old)
			}
		}
		end := len(raw)
		if i+1 < len(tablesAt) {
			end = tablesAt[i+1][0]
		}
		matches := versionLine.FindAllSubmatchIndex(raw[t[0]:end], -1)
		if seen[name] || len(matches) != 1 {
			return nil, fmt.Errorf("missing or duplicate version in %s", name)
		}
		seen[name] = true
		start, stop := t[0]+matches[0][2], t[0]+matches[0][3]
		if string(raw[start:stop]) != old {
			return nil, fmt.Errorf("unexpected version in %s", name)
		}
		buf.Write(raw[pos:start])
		buf.WriteString(next)
		pos = stop
	}
	if len(seen) == 0 || names != nil && (len(seen) != len(names) || index != len(parsed.Package)) {
		return nil, errors.New("incomplete version inventory")
	}
	buf.Write(raw[pos:])
	if names == nil {
		var manifest workspace
		if err := toml.Unmarshal(buf.Bytes(), &manifest); err != nil || manifest.Workspace.Package.Version != next {
			return nil, errors.New("rewritten workspace version did not round-trip")
		}
	} else {
		for i, pkg := range parsed.Package {
			if pkg.Source == "" && names[pkg.Name] {
				parsed.Package[i].Version = next
			}
		}
		var updated lock
		if err := toml.Unmarshal(buf.Bytes(), &updated); err != nil || !slices.Equal(updated.Package, parsed.Package) {
			return nil, errors.New("rewritten package versions did not round-trip")
		}
	}
	return buf.Bytes(), nil
}

// A streaming decoder provides byte offsets, so changing a root version
// does not reformat JSON or replace a nested component's version.
func editJSON(raw []byte, old, next string) ([]byte, error) {
	d := json.NewDecoder(bytes.NewReader(raw))
	if tok, err := d.Token(); err != nil || tok != json.Delim('{') || !json.Valid(raw) {
		return nil, errors.New("expected JSON object")
	}
	var start, end int64
	for d.More() {
		key, err := d.Token()
		if err != nil {
			return nil, err
		}
		var value json.RawMessage
		if err := d.Decode(&value); err != nil {
			return nil, err
		}
		if key != "version" {
			continue
		}
		if end != 0 || string(value) != `"`+old+`"` {
			return nil, fmt.Errorf("expected one root version %s", old)
		}
		end = d.InputOffset()
		start = end - int64(len(value))
	}
	if end == 0 {
		return nil, errors.New("missing version")
	}
	return bytes.Join([][]byte{raw[:start], []byte(`"` + next + `"`), raw[end:]}, nil), nil
}

func Run(root, tag string, set bool) (Result, error) {
	read := func(name string) ([]byte, error) { return os.ReadFile(filepath.Join(root, name)) }
	data, err := read("Cargo.toml")
	if err != nil {
		return Result{}, err
	}
	current, names, err := inventory(root, data)
	if err != nil {
		return Result{}, err
	}
	target := current
	if tag != "" || set {
		target, err = Parse(tag)
		if err != nil {
			return Result{}, err
		}
		if set {
			if semver.Compare("v"+target.Version, "v"+current.Version) <= 0 {
				return Result{}, errors.New("release version must increase in SemVer precedence")
			}
		} else {
			if current != target {
				return Result{}, fmt.Errorf("tag %s does not match workspace %s", tag, current.Version)
			}
			notes, err := read("docs/releases/v" + target.Version + ".md")
			if err != nil {
				return Result{}, err
			}
			if len(bytes.TrimSpace(notes)) == 0 {
				return Result{}, errors.New("empty release notes")
			}
		}
	}
	var plan []output.File
	for _, name := range []string{"Cargo.toml", "Cargo.lock", "packaging/desktop.json", "package.json"} {
		raw, e := read(name)
		// During migration Node still consumes this mirror.
		if name == "package.json" && errors.Is(e, os.ErrNotExist) {
			if _, err := os.Stat(filepath.Join(root, "pnpm-lock.yaml")); errors.Is(err, os.ErrNotExist) {
				continue
			}
		}
		if e != nil {
			return Result{}, e
		}
		var updated []byte
		switch name {
		case "Cargo.toml":
			updated, e = rewrite(raw, nil, current.Version, target.Version)
		case "Cargo.lock":
			updated, e = rewrite(raw, names, current.Version, target.Version)
		default:
			updated, e = editJSON(raw, current.Version, target.Version)
		}
		if e != nil {
			return Result{}, fmt.Errorf("%s: %w", name, e)
		}
		plan = append(plan, output.File{Name: name, Data: updated, Previous: raw})
	}
	return target, output.Apply(root, plan, !set)
}
