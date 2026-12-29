package release

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/MoeForge/moego/json"
)

const (
	sourceJob   = "Source acceptance / Bind candidate source"
	uploadJob   = "Attach and read back verified products"
	sealJob     = "Seal verified release candidate"
	reviewJob   = "Review interrupted release seal"
	publishJob  = "Verify signed artifacts, publish and synchronize update channel"
	recoveryJob = "Resume verified publication or synchronize update channel"
)

type origin struct {
	Workflow int64 `json:"workflow_id"`
	ID       int64 `json:"run_id"`
	Attempt  int   `json:"run_attempt"`
}
type repo struct {
	ID   int64
	Full string `json:"full_name"`
}
type run struct {
	ID                              int64
	Workflow                        int64 `json:"workflow_id"`
	Attempt                         int   `json:"run_attempt"`
	Path, Event, Status, Conclusion string
	Branch                          string `json:"head_branch"`
	SHA                             string `json:"head_sha"`
	Repository                      repo
	Head                            repo `json:"head_repository"`
}

func (r run) origin() origin { return origin{r.Workflow, r.ID, r.Attempt} }
func (r run) route() string  { return fmt.Sprintf("actions/runs/%d", r.ID) }
func (r run) check(p Plan, id int64, attempt int, event string, workflow int64) error {
	if id <= 0 || attempt <= 0 || attempt > 100 || r.ID != id || r.Attempt != attempt || workflow <= 0 || r.Workflow != workflow ||
		r.Path != ".github/workflows/release.yml" || r.Event != event || r.SHA != p.Source || r.Branch == "" || event == "push" && r.Branch != p.Tag ||
		r.Repository.Full != repository || r.Head != r.Repository || r.Repository.ID <= 0 {
		return errors.New("untrusted Release run, tag or source")
	}
	return nil
}
func (a *github) execution(p Plan, id int64, attempt int, event string, latest bool) (run, error) {
	var w struct {
		ID   int64
		Path string
	}
	var r run
	if err := a.get("actions/workflows/release.yml", &w); err != nil {
		return r, err
	}
	path := fmt.Sprintf("actions/runs/%d", id)
	if err := a.get(path+"/attempts/"+strconv.Itoa(attempt), &r); err != nil {
		return r, err
	}
	if err := r.check(p, id, attempt, event, w.ID); err != nil {
		return r, err
	}
	if latest {
		var current run
		if e := a.get(path, &current); e != nil {
			return r, e
		}
		if err := current.check(p, id, attempt, event, w.ID); err != nil {
			return r, fmt.Errorf("release attempt superseded: %w", err)
		}
	}
	return r, nil
}

type job struct {
	ID         int64     `json:"id"`
	RunID      int64     `json:"run_id"`
	Attempt    int       `json:"run_attempt"`
	SHA        string    `json:"head_sha"`
	Name       string    `json:"name"`
	Status     string    `json:"status"`
	Conclusion string    `json:"conclusion"`
	Runner     int64     `json:"runner_id"`
	Created    time.Time `json:"created_at"`
	Started    time.Time `json:"started_at"`
	Ended      time.Time `json:"completed_at"`
}

func (j job) copied() bool {
	return j.Status == "completed" && !j.Started.IsZero() && j.Started.Before(j.Created) && !j.Ended.After(j.Created)
}
func (j job) successful() bool {
	return j.Status == "completed" && j.Conclusion == "success" && !j.Started.IsZero() && !j.Ended.Before(j.Started) && j.Runner > 0
}
func (j job) includes(t time.Time) bool {
	return !j.Started.IsZero() && !t.Before(j.Started) && (j.Ended.IsZero() || !t.After(j.Ended))
}
func (j job) sameExecution(o job) bool {
	return j.Runner == o.Runner && j.Status == o.Status && j.Conclusion == o.Conclusion && j.Started.Equal(o.Started) && j.Ended.Equal(o.Ended)
}

// Retain the newest actual execution, even when it failed. GitHub may copy
// a completed job into subsequent attempts with a different job ID.
func effective(r run, names []string, read func(int) ([]job, error)) (map[string]job, error) {
	selected, copies := map[string]job{}, map[string]job{}
	ids := map[int64]bool{}
	for n := r.Attempt; n >= 1; n-- {
		jobs, err := read(n)
		if err != nil {
			return nil, err
		}
		unique := map[string]bool{}
		for _, j := range jobs {
			if j.ID <= 0 || j.RunID != r.ID || j.SHA != r.SHA || j.Attempt != n || strings.TrimSpace(j.Name) == "" || j.Created.IsZero() {
				return nil, fmt.Errorf("invalid job identity for %q in attempt %d", j.Name, n)
			}
			if !slices.Contains(names, j.Name) {
				continue
			}
			if unique[j.Name] {
				return nil, fmt.Errorf("duplicate job %s", j.Name)
			}
			unique[j.Name] = true
			if _, ok := selected[j.Name]; ok {
				continue
			}
			if ids[j.ID] {
				return nil, errors.New("duplicate GitHub job ID")
			}
			ids[j.ID] = true
			if c, ok := copies[j.Name]; ok && !c.sameExecution(j) {
				return nil, fmt.Errorf("conflicting retained job %s", j.Name)
			}
			if j.copied() {
				copies[j.Name] = j
				continue
			}
			delete(copies, j.Name)
			selected[j.Name] = j
		}
		if len(selected) == len(names) {
			break
		}
	}
	for _, name := range names {
		if _, ok := selected[name]; !ok {
			return nil, fmt.Errorf("missing original execution: %s", name)
		}
	}
	return selected, nil
}

func collection[T any](a *github, path, field string) ([]T, error) {
	var all []T
	var total int
	for i := 1; i <= 50; i++ {
		var raw map[string]json.RawMessage
		if err := a.get(pageURL(path, i), &raw); err != nil {
			return nil, err
		}
		var n int
		var items []T
		if json.Unmarshal(raw["total_count"], &n) != nil || n < 1 || i > 1 && total != n || json.Unmarshal(raw[field], &items) != nil || len(items) == 0 {
			return nil, errors.New("incomplete Actions " + field)
		}
		total = n
		all = append(all, items...)
		if len(all) == total {
			return all, nil
		}
		if len(all) > total || len(items) != 100 {
			return nil, errors.New("inconsistent Actions " + field)
		}
	}
	return nil, errors.New("too many Actions pages")
}
func (a *github) jobs(r run, names []string) (map[string]job, error) {
	return effective(r, names, func(n int) ([]job, error) {
		return collection[job](a, r.route()+"/attempts/"+strconv.Itoa(n)+"/jobs", "jobs")
	})
}

type archive struct {
	ID           int64
	Name, Digest string
	Size         int64     `json:"size_in_bytes"`
	Created      time.Time `json:"created_at"`
	Expires      time.Time `json:"expires_at"`
	Expired      bool
	Run          struct {
		ID       int64
		Repo     int64  `json:"repository_id"`
		HeadRepo int64  `json:"head_repository_id"`
		SHA      string `json:"head_sha"`
	} `json:"workflow_run"`
}
type input struct {
	Name    string    `json:"name"`
	ID      int64     `json:"artifact_id"`
	JobID   int64     `json:"producer_job_id"`
	Digest  string    `json:"digest"`
	Size    int64     `json:"size_in_bytes"`
	Created time.Time `json:"created_at"`
	Report  bool      `json:"report"`
	Run     int64     `json:"run_id,omitempty"`
	Attempt int       `json:"run_attempt,omitempty"`
}

func (r run) artifact(list []archive, j job, name string, report bool) (input, error) {
	var found []archive
	for _, v := range list {
		if v.Name == name {
			found = append(found, v)
		}
	}
	if len(found) != 1 {
		return input{}, fmt.Errorf("expected one archive %s, found %d", name, len(found))
	}
	v := found[0]
	if !j.successful() || j.RunID != r.ID || j.SHA != r.SHA || !j.includes(v.Created) || v.ID <= 0 || v.Size <= 0 || v.Size > 512<<20 ||
		!digestPattern.MatchString(v.Digest) || v.Expired || !time.Now().Before(v.Expires) || v.Run.ID != r.ID || v.Run.Repo != r.Repository.ID || v.Run.HeadRepo != r.Repository.ID || v.Run.SHA != r.SHA {
		return input{}, fmt.Errorf("expired, foreign or invalid artifact %s (#%d) for %s", name, v.ID, j.Name)
	}
	return input{v.Name, v.ID, j.ID, v.Digest, v.Size, v.Created, report, r.ID, j.Attempt}, nil
}

type role struct{ kind, target string }

func (s role) job() string {
	switch s.kind {
	case sourceCheck:
		return sourceJob
	case uploadCheck:
		return uploadJob
	case reviewCheck:
		return reviewJob
	case sealCheck:
		return sealJob
	case runtimeCheck:
		if strings.HasPrefix(s.target, "windows-") {
			return "Verify final Windows installer (" + s.target + ")"
		}
		return "Verify final Linux desktop runtime (" + s.target + ")"
	case cli:
		return "Build compatible standalone CLI / Standalone (" + s.target + ")"
	case desktop:
		if strings.HasPrefix(s.target, "darwin-") {
			return "MyGo macOS / DMG (" + s.target + ")"
		}
		return "Native desktop release (" + s.target + ")"
	}
	return ""
}
func (s role) name(attempt int) string {
	if s.kind == sourceCheck {
		return "source-acceptance-" + strconv.Itoa(attempt)
	}
	return strings.TrimSuffix("release-"+s.kind+"-"+s.target, "-") + "-" + strconv.Itoa(attempt)
}
func (s role) product() bool { return s.kind == cli || s.kind == desktop }
func sourceJobs() []string {
	names := []string{"Native contracts", "Select desktop acceptance targets", "Native desktop (linux-x86_64)", "Native desktop (windows-x86_64)"}
	for _, os := range []string{"ubuntu-24.04", "windows-latest"} {
		names = append(names, "Go development ("+os+")", "Rust development ("+os+", core-tests)", "Rust development ("+os+", desktop-check)")
	}
	for i := range names {
		names[i] = "Source acceptance / " + names[i]
	}
	return names
}
func (p Plan) roles() []role {
	l := []role{{sourceCheck, ""}}
	for _, g := range p.Groups {
		l = append(l, role{g.Kind, g.Target})
	}
	for _, target := range base {
		l = append(l, role{runtimeCheck, target})
	}
	return l
}
func (a *github) resolveInputs(r run, roles []role, others ...string) ([]input, map[string]job, error) {
	names := slices.Clone(others)
	for _, s := range roles {
		names = append(names, s.job())
	}
	jobs, e := a.jobs(r, names)
	if e != nil {
		return nil, nil, e
	}
	for _, name := range names {
		j := jobs[name]
		if !j.successful() {
			return nil, nil, fmt.Errorf("unqualified execution %s (attempt %d, %s %s)", name, j.Attempt, j.Status, j.Conclusion)
		}
	}
	list, e := collection[archive](a, r.route()+"/artifacts", "artifacts")
	if e != nil {
		return nil, nil, e
	}
	ids := map[int64]bool{}
	var out []input
	for _, s := range roles {
		j := jobs[s.job()]
		in, err := r.artifact(list, j, s.name(j.Attempt), !s.product())
		if err != nil {
			return nil, nil, err
		}
		if ids[in.ID] {
			return nil, nil, errors.New("repeated evidence ID")
		}
		ids[in.ID] = true
		out = append(out, in)
	}
	return out, jobs, nil
}
