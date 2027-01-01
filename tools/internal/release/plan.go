// Package release implements the Native publisher. An upload is not a seal
// and a seal is not permission to change a public update channel.
package release

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/qiyuanhuakai/dezirclip/tools/internal/appimage"
	"github.com/qiyuanhuakai/dezirclip/tools/internal/artifact"
	"github.com/qiyuanhuakai/dezirclip/tools/internal/bundle"
	"github.com/qiyuanhuakai/dezirclip/tools/internal/signing"
	"github.com/qiyuanhuakai/dezirclip/tools/internal/standalone"
	"github.com/qiyuanhuakai/dezirclip/tools/internal/version"
	"golang.org/x/mod/semver"
	"runtime"
)

const (
	repository    = "qiyuanhuakai/dezirclip"
	channelTag    = "updater-channels"
	candidateName = "dezirclip-candidate.json"
	desktop       = "desktop"
	cli           = "cli"
	runtimeCheck  = "runtime"
	sourceCheck   = "source"
	uploadCheck   = "upload"
	reviewCheck   = "review"
	sealCheck     = "seal"
)

var base = []string{"windows-x86_64", "windows-aarch64", "linux-x86_64", "linux-aarch64"}
var macs = []string{"darwin-x86_64", "darwin-aarch64"}

type Group struct {
	Kind   string   `json:"kind"`
	Target string   `json:"target"`
	Files  []string `json:"files"`
	Signed []string `json:"signed,omitempty"`
}
type Plan struct {
	Tag     string  `json:"tag"`
	Source  string  `json:"source_revision"`
	Channel string  `json:"channel"`
	Groups  []Group `json:"groups"`
}

func (p Plan) version() string { return strings.TrimPrefix(p.Tag, "v") }
func (p Plan) preview() bool   { return p.Channel == "native-preview" }
func (p Plan) group(kind, target string) (Group, error) {
	for _, g := range p.Groups {
		if g.Kind == kind && g.Target == target {
			return g, nil
		}
	}
	return Group{}, fmt.Errorf("unplanned producer %s/%s", kind, target)
}
func (p Plan) files() []string {
	var files []string
	for _, g := range p.Groups {
		files = append(files, g.Files...)
	}
	slices.Sort(files)
	return files
}
func (p Plan) notes(root string) (string, error) {
	b, err := os.ReadFile(filepath.Join(root, "docs", "releases", p.Tag+".md"))
	if err != nil {
		return "", err
	}
	notes := strings.ReplaceAll(strings.TrimSpace(strings.ReplaceAll(string(b), "\r\n", "\n")), "](../specs/", "](https://github.com/"+repository+"/blob/"+p.Tag+"/docs/specs/")
	if len(notes) == 0 || len(notes) > 16000 {
		return "", errors.New("missing or oversized release notes")
	}
	return notes, nil
}
func plan(tag, revision string, noMac bool) (Plan, error) {
	v, err := version.Parse(tag)
	if err != nil || tag != "v"+v.Version || strings.Contains(tag, "+") || !artifact.IsRevision(revision) || semver.Compare(tag, "v0.4.0-0") < 0 {
		return Plan{}, errors.New("expected Native release tag and full source revision")
	}
	return nativePlan(v, revision, noMac)
}

// The Native subset of the dual release uses the same package names. Keep
// historical inputs out of plan(), which only admits Native-only releases.
func nativePlan(v version.Result, revision string, noMac bool) (Plan, error) {
	tag := "v" + v.Version
	p := Plan{Tag: tag, Source: revision, Channel: "native-stable"}
	if semver.Prerelease(tag) != "" {
		p.Channel = "native-preview"
	} else if noMac {
		return Plan{}, errors.New("stable requires both macOS targets")
	}
	targets := slices.Clone(base)
	if !noMac {
		targets = append(targets, macs...)
	}
	prefix := "DezirClip-MyGo_" + v.Version + "_"
	for _, target := range targets {
		t, _ := artifact.Parse(target)
		g := Group{Kind: desktop, Target: target}
		switch t.OS {
		case "windows":
			arch := "x64"
			if t.CPU == "aarch64" {
				arch = "arm64"
			}
			g.Signed = []string{"DezirClip-" + tag + "-windows-" + arch + "-MyGo-setup.exe"}
		case "linux":
			label := t.Arch()
			if t.CPU == "aarch64" {
				label = t.CPU
			}
			image := prefix + label + ".AppImage"
			g.Signed = []string{image, prefix + t.Arch() + ".deb", fmt.Sprintf("DezirClip-MyGo-%s-%s.%s.rpm", v.RPMVersion, v.RPMRelease, t.CPU)}
			g.Files = append(g.Files, image+".zsync")
			if t.CPU == "x86_64" {
				archVersion := v.RPMVersion + strings.ReplaceAll(strings.TrimPrefix(semver.Prerelease(tag), "-"), ".", "")
				arch := "dezirclip-mygo-bin-" + archVersion + "-1"
				g.Files = append(g.Files, arch+"-x86_64.pkg.tar.zst", arch+".src.tar.gz")
			}
		case "darwin":
			g.Signed = []string{prefix + t.CPU + ".dmg"}
		}
		for _, f := range g.Signed {
			g.Files = append(g.Files, f, f+".sig")
		}
		slices.Sort(g.Files)
		p.Groups = append(p.Groups, g)
		if t.OS != "darwin" {
			name := "dzc-" + v.Version + "-" + target
			if t.OS == "linux" {
				name += ".tar.gz"
			} else {
				name += ".zip"
			}
			p.Groups = append(p.Groups, Group{Kind: cli, Target: target, Files: []string{name, name + ".sha256"}})
		}
	}
	return p, nil
}

type File struct {
	Name string `json:"name"`
	Size int64  `json:"size"`
	Hash string `json:"sha256"`
}

func inspect(path string) (File, error) {
	info, e := os.Lstat(path)
	if e != nil {
		return File{}, e
	}
	if !info.Mode().IsRegular() || info.Size() <= 0 || info.Size() > 512<<20 {
		return File{}, fmt.Errorf("bad release file %q", filepath.Base(path))
	}
	h, e := artifact.HashFile(path)
	return File{filepath.Base(path), info.Size(), h}, e
}
func inventory(dir string, want []string) ([]File, error) {
	li, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	if len(li) != len(want) {
		return nil, fmt.Errorf("expected %d files, found %d under %s", len(want), len(li), dir)
	}
	files := make([]File, len(want))
	for i, d := range li {
		if d.Name() != want[i] {
			return nil, fmt.Errorf("expected %q, found %q", want[i], d.Name())
		}
		f, e := inspect(filepath.Join(dir, d.Name()))
		if e != nil {
			return nil, e
		}
		files[i] = f
	}
	return files, nil
}
func (p Plan) checkGroup(root, dir string, g Group, key signing.Key) error {
	if g.Kind == cli {
		return standalone.Verify(root, p.version(), filepath.Join(dir, g.Files[0]), p.Source, true)
	}
	for _, name := range g.Signed {
		file := filepath.Join(dir, name)
		if e := key.VerifyFile(file, p.version()); e != nil {
			return fmt.Errorf("signature of %s: %w", name, e)
		}
		if strings.HasSuffix(name, ".dmg") && runtime.GOOS != "darwin" {
			t, _ := artifact.Parse(g.Target)
			if err := bundle.VerifyDMG(file, t, p.version(), p.Source); err != nil {
				return err
			}
		}
		if strings.HasSuffix(name, ".AppImage") {
			image, e := os.ReadFile(file)
			if e != nil {
				return e
			}
			control, e := os.ReadFile(file + ".zsync")
			if e != nil {
				return e
			}
			if e = appimage.Verify(name, p.Tag, image, control); e != nil {
				return e
			}
		}
	}
	return nil
}

type platform struct {
	URL       string `json:"url"`
	Signature string `json:"signature"`
}
type manifest struct {
	Version   string              `json:"version"`
	Notes     string              `json:"notes"`
	Platforms map[string]platform `json:"platforms"`
	MyGo      map[string]platform `json:"mygo_platforms"`
}

func (p Plan) index(dir, notes string) (manifest, error) {
	m := manifest{Version: p.version(), Notes: notes, Platforms: map[string]platform{}, MyGo: map[string]platform{}}
	for _, g := range p.Groups {
		if g.Kind != desktop {
			continue
		}
		name := g.Signed[0]
		sig, e := os.ReadFile(filepath.Join(dir, name+".sig"))
		if e != nil {
			return manifest{}, e
		}
		m.MyGo[g.Target] = platform{appimage.Download + p.Tag + "/" + name, strings.TrimSpace(string(sig))}
	}
	return m, nil
}
