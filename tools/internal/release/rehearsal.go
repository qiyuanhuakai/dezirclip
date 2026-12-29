package release

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/qiyuanhuakai/dezirclip/tools/internal/appimage"
	"github.com/qiyuanhuakai/dezirclip/tools/internal/artifact"
)

// A separate local data store exercises the same write, readback and
// recovery paths. No network transport or signing key is present here.
type diskState struct {
	Product, Channels release
	Blobs             map[int64][]byte
	Next              int64
}
type sandbox struct {
	mu    sync.Mutex
	dir   string
	state diskState
	fault func(string) error
}

func (s *sandbox) record(step string) error {
	b, e := encode(s.state)
	if e != nil {
		return e
	}
	if e = os.WriteFile(filepath.Join(s.dir, "journal.json"), b, 0600); e != nil {
		return e
	}
	if s.fault != nil {
		return s.fault(step)
	}
	return nil
}
func (s *sandbox) read(id int64, tag string) (release, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, r := range []release{s.state.Product, s.state.Channels} {
		if r.ID == id && r.Tag == tag {
			r.Assets = slices.Clone(r.Assets)
			return r, nil
		}
	}
	return release{}, errors.New("missing local release")
}
func (s *sandbox) download(v asset) ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	b := s.state.Blobs[v.ID]
	if !v.matches(File{v.Name, int64(len(b)), artifact.Hash(b)}) {
		return nil, errors.New("damaged local asset")
	}
	return b, nil
}
func (s *sandbox) upload(id int64, name string, b []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	r, step := &s.state.Product, "upload"
	if id == s.state.Channels.ID {
		r = &s.state.Channels
		step = "stage"
	} else if name == candidateName {
		step = "seal"
	}
	if r.ID != id || r.find(name).ID != 0 || !r.Draft && r.Tag != channelTag {
		return errors.New("duplicate or invalid local upload")
	}
	s.state.Next++
	now := time.Now().UTC()
	r.Assets = append(r.Assets, asset{s.state.Next, name, int64(len(b)), "uploaded", "sha256:" + artifact.Hash(b), now, now})
	s.state.Blobs[s.state.Next] = b
	return s.record(step)
}
func (s *sandbox) rename(id int64, name string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	r := &s.state.Channels
	if r.find(name).ID != 0 {
		return errors.New("local name taken")
	}
	for i, v := range r.Assets {
		if v.ID != id {
			continue
		}
		step := "activate"
		if strings.Contains(name, "-previous-") {
			step = "backup"
		}
		if s.fault != nil {
			if err := s.fault("before-" + step); err != nil {
				return err
			}
		}
		r.Assets[i].Name = name
		r.Assets[i].Updated = time.Now().UTC()
		return s.record(step)
	}
	return errors.New("missing local asset")
}
func (s *sandbox) publish(id int64, pre bool) error {
	if !s.state.Product.Draft || id != s.state.Product.ID || pre != s.state.Product.Pre {
		return errors.New("wrong local release")
	}
	s.state.Product.Draft = false
	return s.record("publish")
}

func simulatedChannels(tag string) ([]transition, error) {
	p, e := plan(tag, strings.Repeat("b", 40), false)
	if e != nil {
		return nil, e
	}
	m := manifest{Version: p.version(), Notes: "Controlled preview", Platforms: map[string]platform{}, MyGo: map[string]platform{}}
	changes := []transition{}
	for _, g := range p.Groups {
		if g.Kind != desktop {
			continue
		}
		name := g.Signed[0]
		m.MyGo[g.Target] = platform{appimage.Download + tag + "/" + name, "fixture"}
		if !strings.HasSuffix(name, ".AppImage") {
			continue
		}
		meta, e := appimage.Metadata(name, tag)
		if e != nil {
			return nil, e
		}
		b := []byte("Filename: " + name + "\nURL: " + meta.URL + "\n\nexample")
		changes = append(changes, newTransition(meta.Alias, b, tag, "trial"))
	}
	b, e := encode(m)
	if e != nil {
		return nil, e
	}
	return append(changes, newTransition("native-preview.json", b, tag, "trial")), nil
}
func newSandbox(dir string) (*sandbox, error) {
	store := &sandbox{dir: dir, state: diskState{release{ID: 1, Tag: "v0.5.0-rc.1", Draft: true, Pre: true}, release{ID: 2, Tag: channelTag, Pre: true}, map[int64][]byte{}, 10}}
	old, e := simulatedChannels("v0.4.0-rc.4")
	if e != nil {
		return nil, e
	}
	for _, v := range old {
		if e = store.upload(2, v.Name, v.Data); e != nil {
			return nil, e
		}
	}
	if e = store.upload(2, "native-stable.json", []byte("stable-unchanged")); e != nil {
		return nil, e
	}
	p, _ := plan(store.state.Product.Tag, strings.Repeat("b", 40), false)
	for _, name := range p.files() {
		if e = create(filepath.Join(dir, name), []byte("fixture "+name)); e != nil {
			return nil, e
		}
	}
	return store, nil
}
func loadSandbox(dir string) (*sandbox, error) {
	b, e := os.ReadFile(filepath.Join(dir, "journal.json"))
	if e != nil {
		return nil, e
	}
	s := &sandbox{dir: dir}
	if e = decode(b, &s.state); e != nil {
		return nil, e
	}
	return s, nil
}
func (s *sandbox) advance() error {
	r, e := s.read(1, "v0.5.0-rc.1")
	if e != nil {
		return e
	}
	p, _ := plan(r.Tag, strings.Repeat("b", 40), false)
	var files []File
	for _, name := range p.files() {
		f, err := inspect(filepath.Join(s.dir, name))
		if err != nil {
			return err
		}
		if f.Hash != artifact.Hash([]byte("fixture "+name)) {
			return errors.New("original input changed")
		}
		files = append(files, f)
	}
	if r.find(candidateName).ID == 0 {
		r, e = uploadProducts(s, r, s.dir, files)
		if e != nil {
			return e
		}
	}
	if e = readProducts(s, r, files, ""); e != nil {
		return e
	}
	changes, e := simulatedChannels(r.Tag)
	if e != nil {
		return e
	}
	c := candidate{Schema: 2, Tag: r.Tag, Source: p.Source, ReleaseID: r.ID}
	for _, f := range files {
		c.Products = append(c.Products, r.find(f.Name))
	}
	b, e := encode(c)
	if e != nil {
		return e
	}
	snap := snapshot{Release: r, Raw: b, Changes: changes, Candidate: c}
	if r.Draft {
		if e = snap.seal(s); e != nil {
			return e
		}
	}
	channels, e := s.read(2, channelTag)
	if e != nil {
		return e
	}
	if e = snap.promote(s, channels, !r.Draft); e != nil {
		return e
	}
	if len(s.state.Product.Assets) != 33 || s.state.Channels.find("native-stable.json").Digest != "sha256:"+artifact.Hash([]byte("stable-unchanged")) {
		return errors.New("incomplete local rehearsal")
	}
	return nil
}

var stops = []string{"upload", "seal", "publish", "stage", "backup", "activate"}

const interruptedExit = 74

// A private temporary working directory is the only data passed to a child.
// Even if the parent was run on Actions, the child inherits no credentials.
func RehearsalChild(stop string) error {
	if os.Getenv("DZC_REHEARSAL_CHILD") != "1" || !slices.Contains(stops, stop) {
		return errors.New("invalid rehearsal invocation")
	}
	s, e := loadSandbox(".")
	if e != nil {
		return e
	}
	s.fault = func(step string) error {
		if step == stop {
			os.Exit(interruptedExit)
		}
		return nil
	}
	return s.advance()
}
func rehearse(ctx context.Context) error {
	exe, e := os.Executable()
	if e != nil {
		return e
	}
	for _, stop := range stops {
		err := func() error {
			dir, err := os.MkdirTemp("", "dzc-replay-*")
			if err != nil {
				return err
			}
			defer os.RemoveAll(dir)
			if _, err = newSandbox(dir); err != nil {
				return err
			}
			c := exec.CommandContext(ctx, exe, "release", "rehearse-interruption", stop)
			c.Dir = dir
			c.Env = []string{"DZC_REHEARSAL_CHILD=1"}
			for _, name := range []string{"SystemRoot", "TEMP", "TMP", "TMPDIR"} {
				if v := os.Getenv(name); v != "" {
					c.Env = append(c.Env, name+"="+v)
				}
			}
			c.Stderr = os.Stderr
			var exit *exec.ExitError
			if err = c.Run(); !errors.As(err, &exit) || exit.ExitCode() != interruptedExit {
				return fmt.Errorf("expected interrupted %s: %w", stop, err)
			}
			for i := 0; i < 2; i++ {
				s, err := loadSandbox(dir)
				if err != nil {
					return err
				}
				prior := s.state.Next
				if err = s.advance(); err != nil {
					return fmt.Errorf("%s recovery %s: %w", stop, strconv.Itoa(i+1), err)
				}
				if i == 1 && s.state.Next != prior {
					return errors.New("replayed an already verified upload")
				}
			}
			return nil
		}()
		if err != nil {
			return err
		}
	}
	return nil
}
