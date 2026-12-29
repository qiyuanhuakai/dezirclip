package release

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/qiyuanhuakai/dezirclip/tools/internal/appimage"
	"github.com/qiyuanhuakai/dezirclip/tools/internal/artifact"
	"github.com/qiyuanhuakai/dezirclip/tools/internal/version"
	"golang.org/x/mod/semver"
)

type store interface {
	read(int64, string) (release, error)
	download(asset) ([]byte, error)
	upload(int64, string, []byte) error
	rename(int64, string) error
	publish(int64, bool) error
}
type transition struct {
	Name      string
	Data      []byte
	Tag       string
	Operation string
}

func newTransition(name string, data []byte, tag, sealHash string) transition {
	return transition{name, data, tag, artifact.Hash([]byte(name + "\n" + tag + "\n" + sealHash + "\n" + artifact.Hash(data)))}
}

// AppImageUpdate follows a per-architecture zsync alias. Both must be
// verified before switching the in-app preview index. Stable has no aliases.
func (p Plan) transitions(dir string, index, seal []byte) ([]transition, error) {
	var result []transition
	add := func(name string, b []byte) {
		result = append(result, newTransition(name, b, p.Tag, artifact.Hash(seal)))
	}
	if p.preview() {
		for _, g := range p.Groups {
			if g.Kind != desktop || !strings.HasPrefix(g.Target, "linux-") {
				continue
			}
			name := g.Signed[0]
			info, err := appimage.Metadata(name, p.Tag)
			if err != nil {
				return nil, err
			}
			b, err := os.ReadFile(filepath.Join(dir, name+".zsync"))
			if err != nil {
				return nil, err
			}
			add(info.Alias, b)
		}
	}
	add(p.Channel+".json", index)
	for _, tr := range result {
		if v, e := tr.parse(tr.Data); e != nil || v != p.Tag {
			return nil, fmt.Errorf("invalid candidate channel %s", tr.Name)
		}
	}
	return result, nil
}

func (t transition) parse(b []byte) (string, error) {
	fail := errors.New("invalid update channel " + t.Name)
	if len(b) == 0 || len(b) > 1<<20 {
		return "", fail
	}
	switch t.Name {
	case "native-preview.json", "native-stable.json":
		var m manifest
		if decode(b, &m) != nil || len(m.MyGo) < 4 || m.Platforms == nil {
			return "", fail
		}
		tag := "v" + m.Version
		v, e := version.Parse(tag)
		if e != nil || v.Version != m.Version || t.Name == "native-stable.json" && semver.Prerelease(tag) != "" {
			return "", fail
		}
		return tag, nil
	default:
		end := bytes.Index(b, []byte("\n\n"))
		if end <= 0 || end > 8192 {
			return "", fail
		}
		var name, url string
		for _, line := range strings.Split(string(b[:end]), "\n") {
			if s, ok := strings.CutPrefix(line, "Filename: "); ok {
				if name != "" || s == "" {
					return "", fail
				}
				name = s
			}
			if s, ok := strings.CutPrefix(line, "URL: "); ok {
				if url != "" || s == "" {
					return "", fail
				}
				url = s
			}
		}
		fields := strings.Split(name, "_")
		if len(fields) != 3 {
			return "", fail
		}
		tag := "v" + fields[1]
		meta, e := appimage.Metadata(name, tag)
		if e != nil || semver.Prerelease(tag) == "" || meta.Alias != t.Name || meta.URL != url {
			return "", fail
		}
		return tag, nil
	}
}
func (t transition) prefix() string  { return strings.TrimSuffix(t.Name, ".json") }
func (t transition) pending() string { return t.prefix() + "-pending-" + t.Operation + "-" }
func (t transition) previous(id int64) string {
	return fmt.Sprintf("%s-previous-%d-%s.json", t.prefix(), id, t.Operation)
}
func (t transition) stagedName(old asset) string {
	return fmt.Sprintf("%s%d-%s.json", t.pending(), old.ID, strings.TrimPrefix(old.Digest, "sha256:"))
}

type state struct {
	active, old, staged asset
	done                bool
}

func (t transition) check(a store, r release) (state, error) {
	var s state
	fail := errors.New("foreign or inconsistent transition for " + t.Name)
	if r.ID <= 0 || r.Tag != channelTag || r.Draft || !r.Pre {
		return s, fail
	}
	s.active = r.find(t.Name)
	read := func(v asset) ([]byte, error) {
		if !v.valid() || v.Size > 1<<20 {
			return nil, fail
		}
		b, e := a.download(v)
		if e != nil {
			return nil, e
		}
		if !v.matches(File{v.Name, int64(len(b)), artifact.Hash(b)}) {
			return nil, fail
		}
		return b, nil
	}
	for _, x := range r.Assets {
		if !strings.HasPrefix(x.Name, t.prefix()+"-pending-") {
			continue
		}
		if s.staged.ID != 0 || !strings.HasPrefix(x.Name, t.pending()) {
			return s, fail
		}
		s.staged = x
	}
	s.old = s.active
	if s.staged.ID != 0 {
		b, e := read(s.staged)
		if e != nil {
			return s, e
		}
		if !bytes.Equal(t.Data, b) {
			return s, fail
		}
		id, _, _ := strings.Cut(strings.TrimPrefix(s.staged.Name, t.pending()), "-")
		n, e := strconv.ParseInt(id, 10, 64)
		if e != nil || n <= 0 {
			return s, fail
		}
		if s.active.ID == 0 {
			s.old = r.find(t.previous(n))
		}
		if s.old.ID != n || s.staged.Name != t.stagedName(s.old) {
			return s, fail
		}
	}
	// 0.3.3 provisioned the Native channels. A missing active name is
	// recoverable only with the exact previously staged handoff above.
	if s.old.ID == 0 {
		return s, fail
	}
	b, e := read(s.old)
	if e != nil {
		return s, e
	}
	tag, e := t.parse(b)
	if e != nil {
		return s, e
	}
	switch semver.Compare(tag, t.Tag) {
	case 1:
		return s, fmt.Errorf("refusing channel downgrade %s to %s", tag, t.Tag)
	case 0:
		if s.staged.ID != 0 || !bytes.Equal(b, t.Data) {
			return s, fmt.Errorf("different content for existing version %s", tag)
		}
		s.done = true
	}
	return s, nil
}

// Never overwrite an asset. Transfer the old name only after the staged
// identity has been read back. Re-read on any ambiguous rename result.
func (t transition) apply(a store, id int64) error {
	read := func() (state, error) {
		r, e := a.read(id, channelTag)
		if e != nil {
			return state{}, e
		}
		return t.check(a, r)
	}
	s, e := read()
	if e != nil || s.done {
		return e
	}
	old := s.old
	if s.staged.ID == 0 {
		mutation := a.upload(id, t.stagedName(old), t.Data)
		s, e = read()
		if e != nil || s.old != old || s.staged.ID == 0 {
			return errors.Join(mutation, e, errors.New("staging did not bind the active asset"))
		}
	}
	stage := s.staged.ID
	restore := func(cause error) error {
		// Do not replace an unrelated concurrent writer's active channel.
		r, e := a.read(id, channelTag)
		if e != nil {
			return errors.Join(cause, e)
		}
		if r.find(t.Name).ID == stage {
			end, e := t.check(a, r)
			if e == nil && end.done {
				return nil
			}
			return errors.Join(cause, e)
		}
		saved := r.find(t.previous(old.ID))
		if r.find(t.Name).ID == 0 && saved.ID == old.ID && saved.Digest == old.Digest && r.find(t.stagedName(old)).ID == stage {
			mutation := a.rename(saved.ID, t.Name)
			r, e = a.read(id, channelTag)
			if e != nil || r.find(t.Name).ID != old.ID || r.find(t.Name).Digest != old.Digest {
				return errors.Join(cause, mutation, e, errors.New("could not confirm restoration"))
			}
		}
		return cause
	}
	if s.active.ID != 0 {
		if e = a.rename(old.ID, t.previous(old.ID)); e != nil {
			return restore(e)
		}
		s, e = read()
		if e != nil || s.active.ID != 0 || s.old.ID != old.ID || s.staged.ID != stage {
			return restore(errors.Join(e, errors.New("handoff state changed")))
		}
	}
	if e = a.rename(stage, t.Name); e != nil {
		return restore(e)
	}
	result, e := read()
	if e != nil || !result.done || result.active.ID != stage {
		return restore(errors.Join(e, errors.New("failed to read back active channel")))
	}
	return nil
}
func preflightChannels(a store, r release, changes []transition) error {
	for _, tr := range changes {
		if _, e := tr.check(a, r); e != nil {
			return e
		}
	}
	return nil
}
