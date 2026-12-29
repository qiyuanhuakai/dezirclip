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
	"golang.org/x/mod/semver"
)

// Immutable public migration checkpoints. Only their data is read here.
// Keep their old client tests, installer tests and published replay distinct.
var checkpoints = map[string]string{
	"v0.3.3": "f38c585f2e1959bff8b83ebcf89ed1ac3e25cd5250798f2512ae5a6e474c550d",
	"v0.4.4": "6a039be6d282a5e061c7683898ebbaf9a957121c419ed154a7e8ef53bbb999a3",
}

func readV1(a *github, tag string) (release, candidate, error) {
	var c candidate
	r, e := a.lookup(tag, false)
	if e != nil {
		return r, c, e
	}
	seal := r.find(candidateName)
	if r.Draft || r.Pre != (semver.Prerelease(tag) != "") || !seal.valid() || seal.Size > 64<<10 {
		return r, c, errors.New("missing public v1 seal")
	}
	b, e := a.download(seal)
	if e != nil {
		return r, c, e
	}
	if digest, ok := checkpoints[tag]; ok && artifact.Hash(b) != digest {
		return r, c, errors.New("different historical checkpoint")
	}
	if e = decode(b, &c); e != nil {
		return r, c, e
	}
	source, _, e := a.resolve(tag)
	if e != nil {
		return r, c, e
	}
	if c.Schema != 1 || c.Repo != repository || c.Tag != tag || c.ReleaseID != r.ID || c.Source != source || c.Run.ID <= 0 || len(c.Products)+1 != len(r.Assets) || len(c.Inputs) < 1 {
		return r, c, errors.New("incomplete v1 candidate")
	}
	seen := map[string]bool{}
	for _, v := range c.Products {
		cutoff := "Upload verified desktop assets"
		if strings.HasPrefix(v.Name, "dzc-") {
			cutoff = "Publish verified standalone archives"
		}
		got := r.find(v.Name)
		v.Created = got.Created
		if !got.valid() || v != got || v.Updated.After(c.Cutoffs[cutoff]) || seen[v.Name] || v.Name == candidateName || !filepath.IsLocal(v.Name) || filepath.Base(v.Name) != v.Name || strings.ContainsAny(v.Name, `/\`) {
			return r, c, fmt.Errorf("changed historical asset %q", v.Name)
		}
		seen[v.Name] = true
	}
	return r, c, nil
}

func historical(root string, a *github, o options) error {
	r, c, e := readV1(a, o.tag)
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
	if _, ok := checkpoints[o.tag]; !ok || o.dir == "" {
		return errors.New("expected pinned checkpoint and new destination")
	}
	r, c, e := readV1(a, o.tag)
	if e != nil {
		return e
	}
	p, e := plan("v0.4.4", c.Source, false)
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
	v := strings.TrimPrefix(o.tag, "v")
	selectName := func(name string) string { return strings.ReplaceAll(name, "0.4.4", v) }
	if e = parallel(len(g.Files), 3, func(i int) error {
		name := selectName(g.Files[i])
		item := r.find(name)
		b, e := a.download(item)
		if e != nil {
			return e
		}
		return create(filepath.Join(o.dir, name), b)
	}); e != nil {
		return e
	}
	for _, name := range g.Signed {
		name = selectName(name)
		path := filepath.Join(o.dir, name)
		if e = k.VerifyFile(path, v); e != nil {
			return e
		}
		if strings.HasSuffix(name, ".AppImage") {
			image, e := os.ReadFile(path)
			if e != nil {
				return e
			}
			control, e := os.ReadFile(path + ".zsync")
			if e != nil {
				return e
			}
			if e = appimage.Verify(name, o.tag, image, control); e != nil {
				return e
			}
		}
	}
	raw, err := a.download(r.find(candidateName))
	if err != nil || artifact.Hash(raw) != checkpoints[o.tag] {
		return errors.New("checkpoint changed during download")
	}
	if err = create(o.dir+".seal", raw); err != nil {
		return err
	}
	return emit(map[string]any{"tag": o.tag, "revision": c.Source, "run": c.Run, "target": g.Target, "verified": len(g.Files)})
}
