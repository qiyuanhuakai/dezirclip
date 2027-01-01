package release

import (
	"bytes"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/qiyuanhuakai/dezirclip/tools/internal/artifact"
	"github.com/qiyuanhuakai/dezirclip/tools/internal/upgrade"
)

type transfer struct {
	Binding   binding  `json:"binding"`
	Producer  origin   `json:"producer"`
	ReleaseID int64    `json:"release_id"`
	Notes     string   `json:"notes_sha256"`
	Assets    []asset  `json:"products"`
	Verified  verified `json:"evidence"`
}
type channel struct {
	Name  string `json:"name"`
	Asset string `json:"asset_name"`
	SHA   string `json:"sha256"`
}
type candidate struct {
	Schema    int                  `json:"schema_version"`
	Policy    string               `json:"policy"`
	Repo      string               `json:"repository"`
	Tag       string               `json:"tag"`
	Source    string               `json:"source_revision"`
	ReleaseID int64                `json:"release_id"`
	Run       origin               `json:"original_run"`
	Exception *origin              `json:"preview_without_macos,omitempty"`
	Cutoffs   map[string]time.Time `json:"product_cutoffs"`
	Products  []asset              `json:"products"`
	Inputs    []input              `json:"inputs"`
	Builds    []buildIdentity      `json:"builds"`
	Channel   channel              `json:"channel"`
}
type sealReceipt struct {
	Binding  binding `json:"binding"`
	Original origin  `json:"original_run"`
	ID       int64   `json:"release_id"`
	Hash     string  `json:"candidate_sha256"`
	Seal     asset   `json:"seal"`
}
type snapshot struct {
	Release   release
	Raw       []byte
	Index     []byte
	Changes   []transition
	Candidate candidate
}

func (s snapshot) receipt(b binding) sealReceipt {
	return sealReceipt{b, s.Candidate.Run, s.Release.ID, artifact.Hash(s.Raw), s.Release.find(candidateName)}
}

func (p Plan) upload(a *github, root, dir, out string, delivery, producer run) error {
	checks, e := p.collect(a, producer, root, dir, false)
	if e != nil {
		return e
	}
	r, e := p.draft(root, a, true)
	if e != nil {
		return e
	}
	r, e = uploadProducts(a, r, dir, checks.Files)
	if e != nil {
		return e
	}
	t := transfer{p.bind(role{uploadCheck, ""}, delivery.ID, delivery.Attempt), producer.origin(), r.ID, artifact.Hash([]byte(r.Body)), r.Assets, checks}
	return save(out, t)
}

func (p Plan) allowException(a *github, delivery, producer run) error {
	if delivery.ID == producer.ID {
		if delivery.Event != "push" || len(p.Groups) != 10 {
			return errors.New("release needs the complete push matrix")
		}
		return nil
	}
	if delivery.Event != "workflow_dispatch" || delivery.Branch != p.Tag || !p.preview() || len(p.Groups) != 8 ||
		producer.Event != "push" || producer.Status != "completed" || !slices.Contains([]string{"failure", "cancelled", "timed_out"}, producer.Conclusion) {
		return errors.New("only a blocked preview may proceed without macOS")
	}
	_, subject, e := a.resolve(p.Tag)
	if e != nil {
		return e
	}
	if subject == "review-before-seal" {
		return errors.New("explicit review must precede publication")
	}
	names := []string{}
	for _, m := range macs {
		names = append(names, role{desktop, m}.job())
	}
	jobs, e := a.jobs(producer, names)
	if e != nil {
		return e
	}
	blocked := false
	for _, j := range jobs {
		if j.successful() {
			continue
		}
		if j.Status != "completed" || !slices.Contains([]string{"failure", "cancelled", "timed_out"}, j.Conclusion) {
			return errors.New("unexpected macOS job state")
		}
		blocked = true
	}
	if !blocked {
		return errors.New("no blocked macOS producer")
	}
	return nil
}

func (p Plan) reconstruct(a *github, root, dir string, r run) (snapshot, error) {
	var s snapshot
	owner := role{uploadCheck, ""}
	slots, jobs, e := a.resolveInputs(r, []role{owner})
	if e != nil {
		return s, e
	}
	in := slots[0]
	var t transfer
	if e = a.extract(in, "", nil, &t); e != nil {
		return s, e
	}
	if t.Binding != p.bind(owner, r.ID, in.Attempt) || t.Producer.Workflow != r.Workflow || !slices.Equal(t.Verified.Clients, upgrade.Versions(p.version())) {
		return s, errors.New("invalid readback receipt")
	}
	producer := r
	if t.Producer.ID != r.ID {
		producer, e = a.execution(p, t.Producer.ID, t.Producer.Attempt, "push", true)
		if e != nil {
			return s, e
		}
		s.Candidate.Exception = &t.Producer
	} else if t.Producer.Attempt != in.Attempt {
		return s, errors.New("invalid upload attempt")
	}
	if e = p.allowException(a, r, producer); e != nil {
		return s, e
	}
	selected, _, e := a.resolveInputs(producer, p.roles(), sourceJobs()...)
	if e != nil {
		return s, e
	}
	if !slices.Equal(t.Verified.Inputs, selected) {
		return s, errors.New("selected artifacts no longer match original upload")
	}
	if s.Release, e = p.draft(root, a, false); e != nil {
		return s, e
	}
	rel := s.Release
	if t.ReleaseID != rel.ID || t.Notes != artifact.Hash([]byte(rel.Body)) || len(t.Assets) != len(p.files()) {
		return s, errors.New("changed release ID, notes or product count")
	}
	for i, v := range t.Assets {
		if v.Name != p.files()[i] || rel.find(v.Name) != v || v.Updated.After(jobs[uploadJob].Ended) {
			return s, fmt.Errorf("product identity or upload cutoff mismatch: %s", v.Name)
		}
	}
	if e = readProducts(a, rel, t.Verified.Files, dir); e != nil {
		return s, e
	}
	k, e := public(root)
	if e != nil {
		return s, e
	}
	if e = p.checkPublished(root, dir, k); e != nil {
		return s, e
	}
	index, e := p.index(dir, rel.Body)
	if e != nil {
		return s, e
	}
	s.Index, e = encode(index)
	if e != nil {
		return s, e
	}
	s.Candidate = candidate{
		Schema: 2, Policy: "native-desktop-arch-v2", Repo: repository, Tag: p.Tag, Source: p.Source, ReleaseID: rel.ID, Run: r.origin(),
		Exception: s.Candidate.Exception, Cutoffs: map[string]time.Time{uploadJob: jobs[uploadJob].Ended},
		Products: t.Assets, Inputs: append(selected, in), Builds: t.Verified.Builds,
		Channel: channel{p.Channel, p.Channel + ".json", artifact.Hash(s.Index)},
	}
	s.Raw, e = encode(s.Candidate)
	if e != nil {
		return s, e
	}
	if len(s.Raw) > 64<<10 {
		return s, errors.New("candidate exceeds 64 KiB")
	}
	s.Changes, e = p.transitions(dir, s.Index, s.Raw)
	return s, e
}

func (s snapshot) validateSeal(a store, required bool) error {
	v := s.Release.find(candidateName)
	if !required && v.ID == 0 {
		return nil
	}
	if !v.matches(File{candidateName, int64(len(s.Raw)), artifact.Hash(s.Raw)}) {
		return errors.New("candidate identity differs from rebuilt evidence")
	}
	b, e := a.download(v)
	if e != nil {
		return e
	}
	if !bytes.Equal(s.Raw, b) {
		return errors.New("candidate attachment changed")
	}
	return nil
}
func (s *snapshot) seal(a store) error {
	if !s.Release.Draft {
		return errors.New("cannot seal a public release")
	}
	r := s.Release
	if err := s.validateSeal(a, false); err != nil {
		return err
	}
	if err := attach(a, r, candidateName, s.Raw); err != nil {
		return err
	}
	fresh, e := a.read(r.ID, r.Tag)
	if e != nil {
		return e
	}
	if !fresh.Draft || fresh.Body != r.Body || fresh.Pre != r.Pre || len(fresh.Assets) != len(s.Candidate.Products)+1 {
		return errors.New("release changed during sealing")
	}
	for _, v := range s.Candidate.Products {
		if fresh.find(v.Name) != v {
			return errors.New("release product changed during sealing")
		}
	}
	s.Release = fresh
	return s.validateSeal(a, true)
}

func (s snapshot) verifyReceipt(a *github, r run, kind string) error {
	check := role{kind, ""}
	in, jobs, e := a.resolveInputs(r, []role{check})
	if e != nil {
		return e
	}
	var actual sealReceipt
	if e = a.extract(in[0], "", nil, &actual); e != nil {
		return e
	}
	wanted := s.receipt(Plan{Tag: s.Candidate.Tag, Source: s.Candidate.Source}.bind(check, r.ID, in[0].Attempt))
	if actual != wanted {
		return errors.New("review or seal receipt changed")
	}
	if kind == sealCheck {
		j := jobs[check.job()]
		if !j.includes(actual.Seal.Created) || !j.includes(actual.Seal.Updated) {
			return errors.New("candidate outside sealing job")
		}
	}
	return nil
}
func (s snapshot) fresh(a store) error {
	observed, e := a.read(s.Release.ID, s.Release.Tag)
	if e != nil {
		return e
	}
	if !s.Release.same(observed) {
		return errors.New("release changed after review")
	}
	return nil
}

// All remote writes follow an independent successful review or the original
// sealing job. Revalidate the channel before moving either preview alias.
func (s snapshot) promote(a store, channels release, syncOnly bool) error {
	r := s.Release
	if e := s.validateSeal(a, true); e != nil {
		return e
	}
	if e := preflightChannels(a, channels, s.Changes); e != nil {
		return e
	}
	if e := s.fresh(a); e != nil {
		return e
	}
	checkChannel := func() error {
		observed, e := a.read(channels.ID, channelTag)
		if e != nil {
			return e
		}
		if !observed.same(channels) {
			return errors.New("channel changed after preflight")
		}
		return nil
	}
	if e := checkChannel(); e != nil {
		return e
	}
	if syncOnly == r.Draft {
		return errors.New("wrong draft state for publication action")
	}
	if !syncOnly {
		mutation := a.publish(r.ID, r.Pre)
		r.Draft = false
		s.Release = r
		if e := s.fresh(a); e != nil {
			return errors.Join(mutation, e)
		}
		if e := checkChannel(); e != nil {
			return e
		}
	}
	for _, tr := range s.Changes {
		if e := tr.apply(a, channels.ID); e != nil {
			return fmt.Errorf("synchronize %s: %w", tr.Name, e)
		}
	}
	final, e := a.read(channels.ID, channelTag)
	if e != nil {
		return e
	}
	for _, tr := range s.Changes {
		state, err := tr.check(a, final)
		if err != nil || !state.done {
			return errors.Join(err, errors.New("channel activation unconfirmed"))
		}
	}
	for _, old := range channels.Assets {
		if slices.ContainsFunc(s.Changes, func(t transition) bool { return old.Name == t.Name || strings.HasPrefix(old.Name, t.pending()) }) {
			continue
		}
		if final.find(old.Name) != old {
			return fmt.Errorf("unrelated channel asset changed: %s", old.Name)
		}
	}
	return nil
}
