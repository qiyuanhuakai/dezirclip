package release

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/qiyuanhuakai/dezirclip/tools/internal/artifact"
	"github.com/qiyuanhuakai/dezirclip/tools/internal/signing"
	"github.com/qiyuanhuakai/dezirclip/tools/internal/upgrade"
	"github.com/qiyuanhuakai/dezirclip/tools/internal/version"
	"golang.org/x/mod/semver"
)

type options struct {
	command, tag, revision, kind, target, dir, out, pub, build, mode string
	runID                                                            int64
	attempt                                                          int
	rehearsal, noMac                                                 bool
}

func parse(args []string) (options, error) {
	var o options
	if len(args) == 0 {
		return o, errors.New("expected release action")
	}
	o.command = args[0]
	f := flag.NewFlagSet(o.command, flag.ContinueOnError)
	f.StringVar(&o.tag, "tag", "", "candidate tag")
	f.StringVar(&o.revision, "revision", "", "full Git revision")
	f.StringVar(&o.kind, "kind", "", "producer or evidence kind")
	f.StringVar(&o.target, "target", "", "platform name")
	f.StringVar(&o.dir, "dir", "", "package directory")
	f.StringVar(&o.out, "out", "", "new receipt path")
	f.StringVar(&o.pub, "public-key", "", "rehearsal public key file")
	f.StringVar(&o.build, "build-dir", "", "directory with verified desktop binaries")
	f.StringVar(&o.mode, "mode", "", "requested recovery operation")
	f.Int64Var(&o.runID, "run-id", 0, "original Release run ID")
	f.IntVar(&o.attempt, "attempt", 0, "original Release attempt")
	f.BoolVar(&o.rehearsal, "rehearsal", false, "expect disposable signing keys")
	f.BoolVar(&o.noMac, "without-macos", false, "explicit blocked preview")
	if err := f.Parse(args[1:]); err != nil {
		return o, err
	}
	if f.NArg() != 0 || o.attempt < 0 || o.runID < 0 || o.attempt > 100 || o.runID == 0 && o.attempt != 0 || o.runID != 0 && o.attempt == 0 {
		return o, errors.New("invalid arguments or incomplete run/attempt")
	}
	return o, nil
}
func emit(v any) error {
	b, e := encode(v)
	if e != nil {
		return e
	}
	_, e = os.Stdout.Write(b)
	return e
}
func current() (int64, int) {
	id, _ := strconv.ParseInt(os.Getenv("GITHUB_RUN_ID"), 10, 64)
	n, _ := strconv.Atoi(os.Getenv("GITHUB_RUN_ATTEMPT"))
	return id, n
}
func (o options) checkWrite(p Plan) error {
	id, n := current()
	ref := "refs/tags/" + p.Tag
	if os.Getenv("GITHUB_ACTIONS") != "true" || os.Getenv("GITHUB_REPOSITORY") != repository || os.Getenv("GITHUB_REF") != ref ||
		os.Getenv("GITHUB_SHA") != p.Source || os.Getenv("GITHUB_WORKFLOW_REF") != repository+"/.github/workflows/release.yml@"+ref || id <= 0 || n <= 0 || o.rehearsal ||
		semver.Compare(p.Tag, "v0.5.0-0") < 0 {
		return errors.New("publication requires the Release workflow at the exact candidate tag")
	}
	event, mode := os.Getenv("GITHUB_EVENT_NAME"), os.Getenv("DZC_RELEASE_MODE")
	if o.command == "resume-dual-draft" || o.command == "sync-dual-channel" {
		if event != "workflow_dispatch" || o.command != mode || o.runID <= 0 || o.runID == id {
			return errors.New("independent recovery dispatch required")
		}
	} else if o.noMac {
		if event != "workflow_dispatch" || mode != "publish-preview-without-macos" || !p.preview() {
			return errors.New("not a preview exception dispatch")
		}
	} else if event != "push" || mode != "" {
		return errors.New("only the original tag push may publish")
	}
	return nil
}
func (o options) localPlan(root string) (Plan, error) {
	v, e := version.Run(root, o.tag, false)
	if e != nil {
		return Plan{}, e
	}
	if o.tag == "" {
		o.tag = "v" + v.Version
	}
	if o.revision == "" {
		c := exec.Command("git", "rev-parse", "HEAD")
		c.Dir = root
		b, e := c.Output()
		if e != nil {
			return Plan{}, e
		}
		o.revision = strings.TrimSpace(string(b))
	}
	return plan(o.tag, o.revision, o.noMac)
}

// Allow maintainers to inspect a future matrix before changing the workspace
// version. Downloads always require a matching checkout, except for the
// isolated pre-module Windows replay which installs both archived versions.
func (o options) baselineVersions(root string) ([]string, error) {
	if o.tag != "" && o.dir == "" && o.target == "" {
		v, err := version.Parse(o.tag)
		if err != nil || "v"+v.Version != o.tag || semver.Canonical(o.tag) != o.tag {
			return nil, errors.New("expected a canonical candidate tag")
		}
		return upgrade.Versions(v.Version), nil
	}
	if o.tag == "v"+upgrade.PreModule && strings.HasPrefix(o.target, "windows-") {
		return []string{upgrade.Dual, upgrade.PreModule}, nil
	}
	p, err := o.localPlan(root)
	if err != nil {
		return nil, err
	}
	return upgrade.Versions(p.version()), nil
}

func Command(root string, args []string) error {
	o, e := parse(args)
	if e != nil {
		return e
	}
	ctx, cancel := context.WithTimeout(context.Background(), 35*time.Minute)
	defer cancel()
	if o.command == "rehearse" && o.runID == 0 {
		if e = rehearse(ctx); e != nil {
			return e
		}
		return emit(map[string]any{"interrupted": stops, "recovered": true, "replayed": true, "network": false})
	}
	write := slices.Contains([]string{"upload", "seal", "publish", "resume-dual-draft", "sync-dual-channel"}, o.command)
	a := newGithub(ctx, write)
	if o.command == "baselines" {
		inputs, err := o.baselineVersions(root)
		if err != nil {
			return err
		}
		if len(inputs) == 0 {
			return errors.New("no historical upgrade inputs")
		}
		if o.dir == "" && o.target == "" {
			return emit(inputs)
		}
		if o.dir == "" || o.target == "" {
			return errors.New("expected target and parent directory")
		}
		for _, v := range inputs {
			if err := baseline(root, a, options{tag: "v" + v, target: o.target, dir: filepath.Join(o.dir, v)}); err != nil {
				return fmt.Errorf("fetch baseline %s: %w", v, err)
			}
		}
		return nil
	}
	if o.command == "baseline" {
		return baseline(root, a, o)
	}
	if o.command == "replay-windows-checkpoint" {
		return replayWindowsCheckpoint(root, o)
	}
	if (o.command == "verify-published-seal" || o.command == "replay-release-recovery") && o.tag != "" && semver.IsValid(o.tag) && semver.Compare(o.tag, "v0.5.0-0") < 0 {
		if e = historical(root, a, o); e != nil {
			return e
		}
		if o.command == "replay-release-recovery" {
			return rehearse(ctx)
		}
		return nil
	}
	p, e := o.localPlan(root)
	if e != nil {
		return e
	}
	if write {
		if e = o.checkWrite(p); e != nil {
			return e
		}
	}
	id, n := current()
	switch o.command {
	case "check-clients":
		return signing.CheckRevisions(root, p.version())
	case "inspect-dmgs":
		return p.macReadback(a, root)
	case "plan":
		return emit(p)
	case "policy":
		sha, subject, e := a.resolve(p.Tag)
		if e != nil {
			return e
		}
		if sha != p.Source {
			return errors.New("tag does not match checkout")
		}
		return emit(subject == "review-before-seal" && p.preview())
	case "verify":
		if o.dir == "" {
			return errors.New("expected --dir with exact release files")
		}
		k, e := public(root)
		if e != nil {
			return e
		}
		if e = p.checkPublished(root, o.dir, k); e != nil {
			return e
		}
		return emit(p)
	case "test-packages":
		if !o.rehearsal || o.pub == "" || o.dir == "" {
			return errors.New("requires a local rehearsal directory and public key")
		}
		g, err := p.group(desktop, o.target)
		if err != nil {
			return err
		}
		t, err := artifact.Parse(g.Target)
		if err != nil {
			return err
		}
		files, err := inventory(o.dir, g.Files)
		if err != nil {
			return err
		}
		id, err := p.identity(root, "", t)
		if err != nil {
			return err
		}
		b, err := os.ReadFile(o.pub)
		if err != nil {
			return err
		}
		k, err := key(root, true, strings.TrimSpace(string(b)))
		if err != nil {
			return err
		}
		if err = p.checkGroup(root, o.dir, g, k); err != nil {
			return err
		}
		return p.exercise(root, o.dir, g, files, id)
	case "stage", "attest":
		if id <= 0 || n <= 0 || os.Getenv("GITHUB_SHA") != p.Source || os.Getenv("GITHUB_REPOSITORY") != repository {
			return errors.New("missing Actions producer identity")
		}
		b := p.bind(role{o.kind, o.target}, id, n)
		if o.command == "attest" {
			if o.out == "" {
				return errors.New("expected --out for report")
			}
			return p.attest(root, o.dir, o.out, b, o.rehearsal)
		}
		if o.dir == "" {
			return errors.New("expected --dir for product")
		}
		return p.stage(root, o.dir, o.build, o.pub, b, o.rehearsal)
	case "fetch":
		if o.dir == "" {
			return errors.New("expected new output --dir")
		}
		external := o.runID != 0
		if o.runID == 0 {
			o.runID, o.attempt = id, n
		}
		event := "push"
		if o.rehearsal {
			event = "workflow_dispatch"
		}
		r, e := a.execution(p, o.runID, o.attempt, event, external && o.rehearsal)
		if e != nil {
			return e
		}
		if external {
			if r.Status != "completed" || r.ID == id {
				return errors.New("runtime replay requires a separate, completed Release run")
			}
			if o.rehearsal {
				if r.Conclusion != "success" {
					return errors.New("rehearsal did not pass")
				}
				if _, e = a.jobs(r, []string{"Verify rehearsed release archives"}); e != nil {
					return e
				}
			}
		}
		return p.fetch(a, r, root, o.dir, o.target)
	}
	dir, e := os.MkdirTemp("", "dzc-release-*")
	if e != nil {
		return e
	}
	defer os.RemoveAll(dir)
	if o.command == "rehearse" {
		r, e := a.execution(p, o.runID, o.attempt, "workflow_dispatch", false)
		if e != nil {
			return e
		}
		checks, e := p.collect(a, r, root, dir, true)
		if e != nil {
			return e
		}
		if e = rehearse(ctx); e != nil {
			return e
		}
		return emit(checks)
	}
	return o.remote(a, p, root, dir)
}

func (o options) remote(a *github, p Plan, root, dir string) error {
	id, n := current()
	event := "push"
	if o.noMac {
		event = "workflow_dispatch"
	}
	original, attempt := id, n
	if !slices.Contains([]string{"upload", "seal", "publish"}, o.command) {
		original, attempt = o.runID, o.attempt
	}
	if original <= 0 || attempt <= 0 {
		return errors.New("original release run and attempt required")
	}
	r, e := a.execution(p, original, attempt, event, a.writable)
	if e != nil {
		return e
	}
	switch o.command {
	case "upload":
		producer := r
		if o.noMac {
			producer, e = a.execution(p, o.runID, o.attempt, "push", true)
			if e != nil {
				return e
			}
		}
		if e = p.allowException(a, r, producer); e != nil {
			return e
		}
		return p.upload(a, root, dir, o.out, r, producer)
	case "seal", "publish", "review", "verify-published-seal", "replay-release-recovery", "resume-dual-draft", "sync-dual-channel":
	default:
		return fmt.Errorf("unknown release action %q", o.command)
	}
	s, e := p.reconstruct(a, root, dir, r)
	if e != nil {
		return e
	}
	switch o.command {
	case "seal":
		if e = s.seal(a); e != nil {
			return e
		}
		return save(o.out, s.receipt(p.bind(role{sealCheck, ""}, id, n)))
	case "verify-published-seal", "replay-release-recovery":
		if s.Release.Draft {
			return errors.New("expected a public candidate")
		}
		if e = s.validateSeal(a, true); e != nil {
			return e
		}
		if o.command == "replay-release-recovery" {
			if e = rehearse(a.ctx); e != nil {
				return e
			}
		}
		return emit(s.Candidate)
	case "publish":
		if e = s.verifyReceipt(a, r, sealCheck); e != nil {
			return e
		}
	case "review", "resume-dual-draft", "sync-dual-channel":
		action := o.command
		if action == "review" {
			action = o.mode
		}
		if action != "resume-dual-draft" && action != "sync-dual-channel" || s.Release.Draft != (action == "resume-dual-draft") || r.Status != "completed" || id == r.ID || id <= 0 || n <= 0 {
			return errors.New("recovery state, dispatch or action mismatch")
		}
		review, e := a.execution(p, id, n, "workflow_dispatch", true)
		if e != nil {
			return e
		}
		if review.Branch != p.Tag {
			return errors.New("independent review requires the original tag")
		}
		if e = s.validateSeal(a, !s.Release.Draft); e != nil {
			return e
		}
		if o.command == "review" {
			return save(o.out, s.receipt(p.bind(role{reviewCheck, ""}, id, n)))
		}
		if e = s.verifyReceipt(a, review, reviewCheck); e != nil {
			return e
		}
		if s.Release.Draft {
			if e = s.seal(a); e != nil {
				return e
			}
		}
	}
	channels, e := a.lookup(channelTag, false)
	if e != nil {
		return e
	}
	if e = s.promote(a, channels, o.command == "sync-dual-channel"); e != nil {
		return e
	}
	return emit(s.receipt(p.bind(role{"publication", ""}, id, n)))
}
