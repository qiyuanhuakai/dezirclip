package release

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/qiyuanhuakai/dezirclip/tools/internal/artifact"
	"github.com/qiyuanhuakai/dezirclip/tools/internal/signing"
	"github.com/qiyuanhuakai/dezirclip/tools/internal/upgrade"
)

// The runtime job verifies exactly the archive produced by its own target.
// A rerun of just the producer invalidates any prior runtime evidence.
type verified struct {
	Inputs  []input         `json:"inputs"`
	Builds  []buildIdentity `json:"builds"`
	Files   []File          `json:"files"`
	Clients []string        `json:"client_verification"`
}

func (p Plan) collect(a *github, r run, root, dir string, test bool) (verified, error) {
	var out verified
	roles := p.roles()
	inputs, _, e := a.resolveInputs(r, roles, sourceJobs()...)
	if e != nil {
		return out, e
	}
	reports := make([]evidence, len(inputs))
	e = parallel(len(roles), 3, func(i int) error {
		s, in := roles[i], inputs[i]
		if s.product() {
			g, err := p.group(s.kind, s.target)
			if err != nil {
				return err
			}
			reports[i], err = p.restore(a, root, dir, g, in, test)
			return err
		}
		ev := &reports[i]
		if err := a.extract(in, "", nil, ev); err != nil {
			return err
		}
		if ev.Binding != p.bind(s, r.ID, in.Attempt) || ev.Build != nil || ev.RehearsalKey != "" {
			return fmt.Errorf("wrong acceptance identity for %s", in.Name)
		}
		if s.kind == sourceCheck {
			if ev.Parent != nil || len(ev.Files) != 0 || !slices.Equal(ev.Checks, sourceJobs()) {
				return errors.New("incomplete source checks")
			}
		} else if !slices.Equal(ev.Checks, p.runtimeCases(s.target)) || ev.Parent == nil {
			return fmt.Errorf("missing runtime evidence %s", s.target)
		}
		return nil
	})
	if e != nil {
		return out, e
	}
	var fixtures []signing.Fixture
	real, e := signing.Config(root)
	if e != nil {
		return out, e
	}
	for i, s := range roles {
		report := reports[i]
		switch s.kind {
		case desktop:
			out.Builds = append(out.Builds, *report.Build)
			pub := real
			if test {
				pub = report.RehearsalKey
			}
			g, _ := p.group(s.kind, s.target)
			for _, name := range g.Signed {
				path := filepath.Join(dir, name)
				sig, e := os.ReadFile(path + ".sig")
				if e != nil {
					return out, e
				}
				fixtures = append(fixtures, signing.Fixture{Path: path, Version: p.version(), Public: pub, Signature: strings.TrimSpace(string(sig))})
			}
		case runtimeCheck:
			origin := slices.Index(roles, role{desktop, s.target})
			if origin < 0 || *report.Parent != inputs[origin] || !slices.Equal(report.Files, reports[origin].Files) {
				return out, fmt.Errorf("runtime %s did not test the selected artifact", s.target)
			}
		}
	}
	if out.Files, e = inventory(dir, p.files()); e != nil {
		return out, e
	}
	if e = signing.TestClients(root, fixtures); e != nil {
		return out, e
	}
	out.Inputs = inputs
	out.Clients = upgrade.Versions(p.version())
	return out, nil
}

func (p Plan) checkPublished(root, dir string, k signing.Key) error {
	if _, e := inventory(dir, p.files()); e != nil {
		return e
	}
	for _, g := range p.Groups {
		if e := p.checkGroup(root, dir, g, k); e != nil {
			return e
		}
	}
	return nil
}

// No --clobber. Only identical, fully uploaded members can be reused. A
// dropped HTTP response cannot cause another upload of different bytes.
func attach(a store, r release, name string, b []byte) error {
	if !r.Draft {
		return errors.New("refusing to attach to a public release")
	}
	f := File{name, int64(len(b)), artifact.Hash(b)}
	v := r.find(name)
	if v.ID == 0 {
		err := a.upload(r.ID, name, b)
		if err == nil {
			return nil
		}
		after, e := a.read(r.ID, r.Tag)
		if e != nil {
			return errors.Join(err, e)
		}
		if !after.Draft || !after.find(name).matches(f) {
			return err
		}
	} else if !v.matches(f) {
		return fmt.Errorf("existing asset differs: %s", name)
	}
	return nil
}
func matchProducts(r release, files []File, allowCandidate bool) error {
	n := len(files)
	if allowCandidate && r.find(candidateName).ID != 0 {
		n++
	}
	if n != len(r.Assets) {
		return errors.New("unexpected release asset count")
	}
	for _, f := range files {
		if !r.find(f.Name).matches(f) {
			return fmt.Errorf("release asset differs: %s", f.Name)
		}
	}
	return nil
}
func readProducts(a store, r release, files []File, dir string) error {
	if err := matchProducts(r, files, true); err != nil {
		return err
	}
	return parallel(len(files), 4, func(i int) error {
		f := files[i]
		b, e := a.download(r.find(f.Name))
		if e != nil {
			return e
		}
		if artifact.Hash(b) != f.Hash || int64(len(b)) != f.Size {
			return fmt.Errorf("incorrect bytes for %s", f.Name)
		}
		if dir != "" {
			return create(filepath.Join(dir, f.Name), b)
		}
		return nil
	})
}
func uploadProducts(a store, r release, dir string, files []File) (release, error) {
	if !r.Draft {
		return r, errors.New("already published")
	}
	for _, v := range r.Assets {
		if !slices.ContainsFunc(files, func(f File) bool { return v.matches(f) }) {
			return r, fmt.Errorf("unexpected or conflicting draft file %s", v.Name)
		}
	}
	e := parallel(len(files), 4, func(i int) error {
		f := files[i]
		b, err := os.ReadFile(filepath.Join(dir, f.Name))
		if err != nil {
			return err
		}
		if artifact.Hash(b) != f.Hash {
			return fmt.Errorf("modified product %s", f.Name)
		}
		return attach(a, r, f.Name, b)
	})
	if e != nil {
		return r, e
	}
	fresh, e := a.read(r.ID, r.Tag)
	if e != nil {
		return r, e
	}
	if !fresh.Draft || r.Body != fresh.Body || r.Pre != fresh.Pre {
		return r, errors.New("draft changed while uploading")
	}
	if e = matchProducts(fresh, files, false); e != nil {
		return r, e
	}
	if e = readProducts(a, fresh, files, ""); e != nil {
		return r, e
	}
	return fresh, nil
}
