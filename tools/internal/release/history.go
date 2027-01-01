package release

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/qiyuanhuakai/dezirclip/tools/internal/artifact"
	"github.com/qiyuanhuakai/dezirclip/tools/internal/upgrade"
	"github.com/qiyuanhuakai/dezirclip/tools/internal/version"
	"golang.org/x/mod/semver"
)

// Parse the same pinned bytes at download time and again in the offline
// installer job. A new-style checkpoint binds the installed desktop AND
// its native module to a complete published build of this exact version.
func pinned(raw []byte, cp upgrade.Checkpoint) (candidate, Plan, error) {
	var c candidate
	if artifact.Hash(raw) != cp.SealSHA256 {
		return c, Plan{}, errors.New("wrong checkpoint digest")
	}
	v, e := version.Parse(cp.Version)
	if e != nil {
		return c, Plan{}, e
	}
	p, e := nativePlan(v, cp.Revision, false)
	if e != nil {
		return c, Plan{}, e
	}
	if cp.Schema == 1 {
		e = decode(raw, &c)
	} else {
		e = receipt(raw, &c)
	}
	if e != nil {
		return c, p, e
	}
	if c.Schema != cp.Schema || c.Repo != repository || c.Tag != cp.Tag() || c.Source != cp.Revision ||
		c.ReleaseID <= 0 || c.Run.ID <= 0 || c.Run.Attempt <= 0 || c.Run.Workflow <= 0 || len(c.Inputs) == 0 {
		return c, p, errors.New("wrong checkpoint identity")
	}
	switch cp.Schema {
	case 1:
		if c.Policy != "native-desktop-arch-v1" && c.Policy != "dual-desktop-arch-v1" {
			return c, p, errors.New("unsupported historical policy")
		}
	case 2:
		if err := p.checkV2(c); err != nil {
			return c, p, err
		}
	default:
		return c, p, errors.New("unknown checkpoint schema")
	}
	return c, p, nil
}

func (p Plan) checkV2(c candidate) error {
	roles := append(p.roles(), role{uploadCheck, ""})
	cutoff := c.Cutoffs[uploadJob]
	files := p.files()
	if c.Policy != "native-desktop-arch-v2" || c.Exception != nil || len(c.Products) != len(files) ||
		len(c.Inputs) != len(roles) || len(c.Builds) != len(base)+len(macs) || cutoff.IsZero() ||
		c.Channel.Name != p.Channel || c.Channel.Asset != p.Channel+".json" || !digestPattern.MatchString("sha256:"+c.Channel.SHA) {
		return errors.New("incomplete Native v2 checkpoint")
	}
	for i, f := range c.Products {
		if !f.valid() || f.Name != files[i] || f.Updated.After(cutoff) {
			return fmt.Errorf("invalid sealed product %q", f.Name)
		}
	}
	ids, jobs := map[int64]bool{}, map[int64]bool{}
	for i, input := range c.Inputs {
		if input.Run != c.Run.ID || input.Attempt < 1 || input.Attempt > c.Run.Attempt ||
			input.Name != roles[i].name(input.Attempt) || input.Report == roles[i].product() ||
			input.ID <= 0 || input.JobID <= 0 || ids[input.ID] || jobs[input.JobID] || input.Size <= 0 ||
			!digestPattern.MatchString(input.Digest) || input.Created.IsZero() || input.Created.After(cutoff) {
			return fmt.Errorf("invalid checkpoint input %q", input.Name)
		}
		ids[input.ID], jobs[input.JobID] = true, true
	}
	for _, target := range append(slices.Clone(base), macs...) {
		t, _ := artifact.Parse(target)
		if _, err := p.checkpointBuild(c, t); err != nil {
			return err
		}
	}
	return nil
}

func (p Plan) checkpointBuild(c candidate, t artifact.Target) (buildIdentity, error) {
	for _, id := range c.Builds {
		if p.validIdentity(&id, t) {
			return id, nil
		}
	}
	return buildIdentity{}, fmt.Errorf("missing or invalid checkpoint build for %s", t.Triple())
}

// Unpinned historical audits remain read-only and limited to v1. No
// unpinned release can enter the installer or client matrix.
func readHistory(a *github, tag string) (release, candidate, error) {
	var c candidate
	r, e := a.lookup(tag, false)
	if e != nil {
		return r, c, e
	}
	seal := r.find(candidateName)
	if r.Draft || r.Pre != (semver.Prerelease(tag) != "") || !seal.valid() || seal.Size > 64<<10 {
		return r, c, errors.New("missing public seal")
	}
	b, e := a.download(seal)
	if e != nil {
		return r, c, e
	}
	if cp, ok := upgrade.Lookup(strings.TrimPrefix(tag, "v")); ok {
		c, _, e = pinned(b, cp)
	} else if e = decode(b, &c); e == nil && c.Schema != 1 {
		e = errors.New("unregistered checkpoint")
	}
	if e != nil {
		return r, c, e
	}
	source, _, e := a.resolve(tag)
	if e != nil {
		return r, c, e
	}
	if c.Repo != repository || c.Tag != tag || c.ReleaseID != r.ID || c.Source != source || c.Run.ID <= 0 || len(c.Products)+1 != len(r.Assets) || len(c.Inputs) < 1 {
		return r, c, errors.New("incomplete historical candidate")
	}
	seen := map[string]bool{}
	for _, v := range c.Products {
		cutoff := uploadJob
		got := r.find(v.Name)
		if c.Schema == 1 {
			cutoff = "Upload verified desktop assets"
			if strings.HasPrefix(v.Name, "dzc-") {
				cutoff = "Publish verified standalone archives"
			}
			v.Created = got.Created // v1 seals predate created_at.
		}
		if !got.valid() || v != got || v.Updated.After(c.Cutoffs[cutoff]) || seen[v.Name] || v.Name == candidateName || !filepath.IsLocal(v.Name) || filepath.Base(v.Name) != v.Name || strings.ContainsAny(v.Name, "/\\") {
			return r, c, fmt.Errorf("changed historical asset %q", v.Name)
		}
		seen[v.Name] = true
	}
	return r, c, nil
}

func historical(root string, a *github, o options) error {
	r, c, e := readHistory(a, o.tag)
	if e != nil {
		return e
	}
	if c.Run.ID != o.runID || c.Run.Attempt != o.attempt {
		return errors.New("historical attempt differs from seal")
	}
	p := Plan{Tag: c.Tag, Source: c.Source}
	run, e := a.execution(p, o.runID, o.attempt, "push", false)
	if e != nil {
		return e
	}
	if run.origin() != c.Run || run.Status != "completed" {
		return errors.New("unverified original workflow")
	}
	names := []string{"Upload verified desktop assets", "Publish verified standalone archives", sourceJob}
	for _, t := range append(slices.Clone(base), macs...) {
		name := role{desktop, t}.job()
		if c.Policy == "dual-desktop-arch-v1" {
			name = strings.Replace(name, "Native desktop release", "Dual desktop release", 1)
		}
		names = append(names, name)
		if slices.Contains(base, t) {
			names = append(names, role{cli, t}.job())
		}
	}
	jobs, e := a.jobs(run, names)
	if e != nil {
		return e
	}
	all, e := collection[archive](a, run.route()+"/artifacts", "artifacts")
	if e != nil {
		return e
	}
	// Re-resolve runtime gate names from their recorded job IDs for v1.
	for n := 1; n <= run.Attempt; n++ {
		li, err := collection[job](a, run.route()+fmt.Sprintf("/attempts/%d/jobs", n), "jobs")
		if err != nil {
			return err
		}
		for _, j := range li {
			if slices.ContainsFunc(c.Inputs, func(v input) bool { return v.JobID == j.ID }) && !slices.Contains(names, j.Name) {
				names = append(names, j.Name)
			}
		}
	}
	jobs, e = a.jobs(run, names)
	if e != nil {
		return e
	}
	bound := map[int64]bool{}
	for _, v := range c.Inputs {
		for _, j := range jobs {
			if j.ID != v.JobID {
				continue
			}
			actual, err := run.artifact(all, j, v.Name, v.Report)
			if err != nil {
				return err
			}
			if v.Run == 0 {
				actual.Run = 0
				actual.Attempt = 0
			}
			if actual != v || bound[j.ID] {
				return fmt.Errorf("historical binding mismatch %s", v.Name)
			}
			if t, ok := c.Cutoffs[j.Name]; ok && !t.Equal(j.Ended) {
				return errors.New("changed historical cutoff")
			}
			bound[j.ID] = true
		}
	}
	if len(bound) != len(c.Inputs) || len(bound) != len(names) {
		return errors.New("unresolved historical inputs")
	}
	dir, e := os.MkdirTemp("", "dzc-historical-*")
	if e != nil {
		return e
	}
	defer os.RemoveAll(dir)
	var files []File
	for _, v := range c.Products {
		files = append(files, File{v.Name, v.Size, strings.TrimPrefix(v.Digest, "sha256:")})
	}
	if e = readProducts(a, r, files, dir); e != nil {
		return e
	}
	k, e := public(root)
	if e != nil {
		return e
	}
	signed := 0
	for _, f := range files {
		if name, ok := strings.CutSuffix(f.Name, ".sig"); ok {
			if e = k.VerifyFile(filepath.Join(dir, name), p.version()); e != nil {
				return e
			}
			signed++
		}
	}
	if c.Policy == "native-desktop-arch-v1" {
		if signed != 10 || len(files) != 32 {
			return errors.New("incomplete Native historical matrix")
		}
	} else if c.Policy != "dual-desktop-arch-v1" || signed != 18 || len(files) != 52 {
		return errors.New("unsupported historical matrix")
	}
	return emit(map[string]any{"tag": p.Tag, "historical": true, "inputs": len(bound), "verified": len(files), "signed": signed, "run": c.Run})
}

func baseline(root string, a *github, o options) error {
	cp, ok := upgrade.Lookup(strings.TrimPrefix(o.tag, "v"))
	if !ok || o.tag != cp.Tag() || o.dir == "" {
		return errors.New("expected pinned checkpoint and new destination")
	}
	r, c, e := readHistory(a, o.tag)
	if e != nil {
		return e
	}
	v, e := version.Parse(cp.Version)
	if e != nil {
		return e
	}
	p, e := nativePlan(v, c.Source, false)
	if e != nil {
		return e
	}
	g, e := p.group(desktop, o.target)
	if e != nil {
		return e
	}
	k, e := public(root)
	if e != nil {
		return e
	}
	if e = os.Mkdir(o.dir, 0755); e != nil {
		return e
	}
	if e = parallel(len(g.Files), 3, func(i int) error {
		name := g.Files[i]
		b, e := a.download(r.find(name))
		if e != nil {
			return e
		}
		return create(filepath.Join(o.dir, name), b)
	}); e != nil {
		return e
	}
	if e = p.checkGroup(root, o.dir, g, k); e != nil {
		return e
	}
	raw, err := a.download(r.find(candidateName))
	if err != nil || artifact.Hash(raw) != cp.SealSHA256 {
		return errors.New("checkpoint changed during download")
	}
	if err = create(o.dir+".seal", raw); err != nil {
		return err
	}
	return emit(map[string]any{"tag": o.tag, "revision": c.Source, "run": c.Run, "target": g.Target, "verified": len(g.Files)})
}
