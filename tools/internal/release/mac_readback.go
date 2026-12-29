package release

import (
	"errors"
	"fmt"
	"os"
	"strconv"

	"github.com/qiyuanhuakai/dezirclip/tools/internal/artifact"
)

// Standalone macOS workflow dispatches have no parent Release job prefix.
// Require the actual producer in the selected attempt, including retained jobs.
func (p Plan) macReadback(a *github, root string) error {
	id, n := current()
	var r run
	if err := a.get(fmt.Sprintf("actions/runs/%d/attempts/%d", id, n), &r); err != nil {
		return err
	}
	if id <= 0 || n <= 0 || r.ID != id || r.Attempt != n || r.SHA != p.Source || !artifact.IsRevision(p.Source) ||
		r.Path != ".github/workflows/macos-mygo.yml" || r.Repository.Full != repository || r.Head != r.Repository ||
		r.Event != "push" && r.Event != "workflow_dispatch" {
		return errors.New("unexpected DMG producer")
	}
	var names []string
	for _, target := range macs {
		names = append(names, "DMG ("+target+")")
	}
	jobs, err := a.jobs(r, names)
	if err != nil {
		return err
	}
	list, err := collection[archive](a, r.route()+"/artifacts", "artifacts")
	if err != nil {
		return err
	}
	dir, err := os.MkdirTemp("", "dzc-dmgs-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	for i, target := range macs {
		j := jobs[names[i]]
		in, e := r.artifact(list, j, "release-desktop-"+target+"-"+strconv.Itoa(j.Attempt), false)
		if e != nil {
			return e
		}
		g, e := p.group(desktop, target)
		if e != nil {
			return e
		}
		ev, e := p.restore(a, root, dir, g, in, true)
		if e != nil {
			return e
		}
		if e = emit(ev); e != nil {
			return e
		}
	}
	return nil
}
