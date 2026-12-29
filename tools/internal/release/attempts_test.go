package release

import (
	"context"
	"os"
	"testing"
	"time"
)

const revision = "8f73703a6de21cdb4dae2457a0b2f0e796660eac"

func TestCompleteMatrix(t *testing.T) {
	for _, v := range []string{"v0.4.4", "v0.5.0-rc.1", "v0.5.0", "v1.0.0"} {
		p, e := plan(v, revision, false)
		if e != nil {
			t.Fatal(e)
		}
		signed := 0
		for _, g := range p.Groups {
			signed += len(g.Signed)
		}
		if len(p.files()) != 32 || signed != 10 || p.preview() != (v == "v0.5.0-rc.1") {
			t.Fatal(p)
		}
		if _, err := plan(v, revision, true); (err == nil) != p.preview() {
			t.Fatal("illegal exception", v)
		}
	}
	for _, v := range []string{"v0.5.0-rc.1+local", "v0.5.0.1", "v0.5.0-rc.01", "v0.3.3", "0.5.0"} {
		if _, err := plan(v, revision, false); err == nil {
			t.Fatal(v)
		}
	}
}
func TestAttempts(t *testing.T) {
	now := time.Now().UTC()
	run := run{ID: 66, Attempt: 3, SHA: revision, Repository: repo{1, repository}}
	first := job{ID: 100, Name: "mac", Runner: 10, RunID: 66, SHA: revision, Attempt: 1, Created: now.Add(-4 * time.Minute), Started: now.Add(-3 * time.Minute), Ended: now.Add(-2 * time.Minute), Status: "completed", Conclusion: "success"}
	copy1 := first
	copy1.Attempt = 2
	copy1.ID++
	copy1.Created = now.Add(-time.Minute)
	copy2 := copy1
	copy2.ID++
	copy2.Attempt = 3
	read := func(i int) ([]job, error) { return []job{[]job{first, copy1, copy2}[i-1]}, nil }
	selected, e := effective(run, []string{"mac"}, read)
	if e != nil || selected["mac"] != first {
		t.Fatal(selected, e)
	}
	copy2.Runner++
	if _, e := effective(run, []string{"mac"}, read); e == nil {
		t.Fatal("conflicting receipt")
	}
	copy2.Runner--
	copy2.Started = now.Add(-10 * time.Second)
	copy2.Ended = now
	for _, s := range []string{"failure", "cancelled", "skipped"} {
		copy2.Conclusion = s
		got, e := effective(run, []string{"mac"}, read)
		if e != nil || got["mac"] != copy2 || got["mac"].successful() {
			t.Fatal(got, e)
		}
	}
	a := archive{Name: "mac-1", ID: 123, Digest: "sha256:" + revision + revision[:24], Created: first.Ended, Size: 300, Expires: now.Add(time.Hour)}
	a.Run.Repo = 1
	a.Run.HeadRepo = 1
	a.Run.SHA = revision
	a.Run.ID = 66
	if _, e := run.artifact([]archive{a}, first, a.Name, false); e != nil {
		t.Fatal(e)
	}
	for _, modify := range []func(*archive){func(x *archive) { x.Expired = true }, func(x *archive) { x.Size = 0 }, func(x *archive) { x.Run.SHA = "other" }, func(x *archive) { x.Run.HeadRepo++ }, func(x *archive) { x.Created = now }, func(x *archive) { x.Run.ID++ }, func(x *archive) { x.Digest = "bad" }} {
		b := a
		modify(&b)
		if _, e := run.artifact([]archive{b}, first, a.Name, false); e == nil {
			t.Fatal("wrong origin accepted", b)
		}
	}
}

// Opt in to a read-only cross-check against the last pre-migration release.
func TestReleaseAPI(t *testing.T) {
	if os.Getenv("DZC_AUDIT_044") != "1" {
		t.Skip("requires historical Actions evidence")
	}
	p, _ := plan("v0.4.4", revision, false)
	a := newGithub(context.Background(), false)
	sha, _, e := a.resolve(p.Tag)
	if e != nil || sha != revision {
		t.Fatal(sha, e)
	}
	r, e := a.execution(p, 52519931503, 1, "push", false)
	if e != nil {
		t.Fatal(e)
	}
	in, jobs, e := a.resolveInputs(r, []role{{sourceCheck, ""}, {desktop, "linux-x86_64"}, {desktop, "darwin-aarch64"}}, sourceJobs()...)
	if e != nil {
		t.Fatal(e)
	}
	if len(jobs) != 13 || in[0].ID != 18145930162 {
		t.Fatal(in)
	}
	release, e := a.read(502351980, p.Tag)
	if e != nil {
		t.Fatal(e)
	}
	if len(release.Assets) != 33 {
		t.Fatal(len(release.Assets))
	}
	for _, name := range p.files() {
		if !release.find(name).valid() {
			t.Fatal(name)
		}
	}
	if _, e = a.download(release.find(candidateName)); e != nil {
		t.Fatal(e)
	}
	if e = a.change("PATCH", "read-only", nil); e == nil {
		t.Fatal("write allowed")
	}
}
