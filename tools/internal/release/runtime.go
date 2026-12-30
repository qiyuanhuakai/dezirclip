package release

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/qiyuanhuakai/dezirclip/tools/internal/acceptance"
	"github.com/qiyuanhuakai/dezirclip/tools/internal/artifact"
)

// Rebind every historical input to its immutable public seal immediately before
// installing it. These signatures and digests never come from rehearsal keys.
func oldPackages(root, parent, target, v string) (acceptance.Packages, error) {
	dir := filepath.Join(parent, v)
	old := acceptance.Packages{Dir: dir, Version: v, Files: map[string]string{}}
	b, e := os.ReadFile(dir + ".seal")
	if e != nil {
		return old, e
	}
	tag := "v" + v
	if artifact.Hash(b) != checkpoints[tag] {
		return old, errors.New("wrong checkpoint digest")
	}
	var c candidate
	if e = decode(b, &c); e != nil {
		return old, e
	}
	old.Revision = c.Source
	p, e := plan("v0.4.4", c.Source, false)
	if e != nil {
		return old, e
	}
	p.Tag = tag
	group, e := p.group(desktop, target)
	if e != nil {
		return old, e
	}
	for _, names := range [][]string{group.Files, group.Signed} {
		for i, n := range names {
			names[i] = strings.ReplaceAll(n, "0.4.4", v)
		}
	}
	files, e := inventory(dir, group.Files)
	if e != nil {
		return old, e
	}
	for _, f := range files {
		found := false
		for _, asset := range c.Products {
			if asset.Name == f.Name && asset.Digest == "sha256:"+f.Hash && asset.Size == f.Size {
				found = true
				break
			}
		}
		if !found {
			return old, fmt.Errorf("checkpoint member changed: %s", f.Name)
		}
		old.Files[f.Name] = f.Hash
	}
	k, e := public(root)
	if e != nil {
		return old, e
	}
	return old, p.checkGroup(root, dir, group, k)
}

// Replay the last signed pre-module upgrade without making a v2 producer
// receipt or allowing a historical binary to qualify as a current build.
func replayWindowsCheckpoint(root string, o options) error {
	t, e := artifact.Parse(o.target)
	if e != nil || t.OS != "windows" || !t.Native() || o.tag != "v0.4.4" || o.dir == "" || o.out == "" ||
		o.runID <= 0 || o.attempt <= 0 || o.rehearsal || o.noMac || os.Getenv("GH_TOKEN") != "" {
		return errors.New("expected a signed Windows checkpoint on the matching disposable runner")
	}
	current, e := oldPackages(root, o.dir, o.target, "0.4.4")
	if e != nil {
		return e
	}
	previous, e := oldPackages(root, o.dir, o.target, "0.3.3")
	if e != nil {
		return e
	}
	raw, e := os.ReadFile(filepath.Join(o.dir, "0.4.4.seal"))
	var c candidate
	if e != nil || artifact.Hash(raw) != checkpoints[o.tag] || decode(raw, &c) != nil ||
		c.Tag != o.tag || c.Run.ID != o.runID || c.Run.Attempt != o.attempt {
		return errors.New("original run does not match the published Windows checkpoint")
	}
	if err := acceptance.ReplayWindowsUpgrade(root, t, current, previous); err != nil {
		return err
	}
	return save(o.out, map[string]any{
		"historical_replay": true, "run": c.Run, "tag": c.Tag, "revision": c.Source,
		"target": o.target, "files": current.Files, "previous": previous.Files,
	})
}

// No caller-supplied "tests passed" report is accepted. The job creates a
// receipt only after the platform driver and a second inventory both pass.
func (p Plan) exercise(root, dir string, g Group, files []File, id *buildIdentity) error {
	t, e := artifact.Parse(g.Target)
	if e != nil || !t.Native() || !p.validIdentity(id, t) {
		return errors.New("runtime requires native runner and exact build identity")
	}
	dir, e = filepath.Abs(dir)
	if e != nil {
		return e
	}
	current := acceptance.Packages{Dir: dir, Version: p.version(), Revision: p.Source, Files: map[string]string{}, Desktop: id.Desktop, Module: id.Module}
	for _, f := range files {
		current.Files[f.Name] = f.Hash
	}
	var previous []acceptance.Packages
	for _, v := range []string{"0.3.3", "0.4.4"} {
		old, err := oldPackages(root, filepath.Dir(dir), g.Target, v)
		if err != nil {
			return fmt.Errorf("baseline %s: %w", v, err)
		}
		previous = append(previous, old)
	}
	if e = acceptance.VerifyPackages(root, t, current, previous); e != nil {
		return e
	}
	again, e := inventory(dir, g.Files)
	if e != nil || !slices.Equal(files, again) {
		return errors.New("candidate inputs changed during acceptance")
	}
	return nil
}
