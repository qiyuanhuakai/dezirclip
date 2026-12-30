package acceptance

import (
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/MoeForge/moego/json"
)

// Take only numeric samples from the three known members of this private
// session. Neither command lines, paths, contents nor identifiers are logged.
func sampleResident(round int, stage string, members ...int) error {
	total, swap, files := 0, 0, 0
	for _, pid := range members {
		if pid <= 1 {
			return errors.New("missing private session process")
		}
		dir := "/proc/" + strconv.Itoa(pid)
		status, e := os.ReadFile(dir + "/status")
		if e != nil {
			return e
		}
		fds, e := os.ReadDir(dir + "/fd")
		if e != nil {
			return e
		}
		files += len(fds)
		rss := 0
		for _, line := range strings.Split(string(status), "\n") {
			fields := strings.Fields(line)
			if len(fields) != 3 || fields[2] != "kB" {
				continue
			}
			value, e := strconv.Atoi(fields[1])
			if e != nil {
				return e
			}
			switch fields[0] {
			case "VmRSS:":
				rss = value
			case "VmSwap:":
				swap += value
			}
		}
		if rss <= 0 {
			return errors.New("process exited during observation")
		}
		total += rss
	}
	fmt.Fprintf(os.Stderr, "Resident round=%d stage=%s members=%d rss_kib=%d swap_kib=%d descriptors=%d\n", round, stage, len(members), total, swap, files)
	return nil
}

func (n *nativeSession) observe() error {
	var host struct {
		PID int `json:"pid"`
	}
	if e := json.Unmarshal([]byte(n.c.call("service", "desktop-endpoint")), &host); e != nil || host.PID <= 1 {
		return errors.New("no authenticated service owner")
	}
	owner := n.resident.cmd.Process.Pid
	for round := 1; round <= 3; round++ {
		var renderer int
		// The first renderer gives one cold activation, five warm-ups and 30
		// observations. The next two catch leaks across idle destruction.
		trials := 6
		if round == 1 {
			trials += 30
		}
		for trial := range trials {
			start := time.Now()
			if e := n.chord(controlKey, shiftKey, f8Key); e != nil {
				return e
			}
			if _, e := n.row(mainTitle, decoy); e != nil {
				return e
			}
			visible := time.Since(start)
			pid := n.pid(n.viewable(mainTitle))
			if pid <= 1 || pid == owner || pid == host.PID || renderer != 0 && renderer != pid {
				return errors.New("unexpected renderer lifetime")
			}
			renderer = pid
			stage := "warm"
			if trial == 0 {
				stage = "new"
			}
			if trial == 0 || trial == trials-1 {
				if e := sampleResident(round, stage, owner, host.PID, pid); e != nil {
					return e
				}
			}
			input, e := n.row(mainTitle, "")
			if e != nil {
				return e
			}
			if e = n.click(1, input); e != nil {
				return e
			}
			if e = n.field(mainTitle, ""); e != nil {
				return e
			}
			// Supersede a query whose results do not include the final match.
			start = time.Now()
			for _, term := range []string{"unmatched", "english", query} {
				if e = n.chord(controlKey, 'a'); e != nil {
					return e
				}
				if e = n.typeText(term); e != nil {
					return e
				}
			}
			if e = n.field(mainTitle, query); e != nil {
				return e
			}
			if e = n.wait("latest search wins", func() bool {
				_, match := n.area(mainTitle, budget)
				_, old := n.area(mainTitle, decoy)
				_, stale := n.area(mainTitle, "English row")
				return match && !old && !stale
			}); e != nil {
				return e
			}
			fmt.Fprintf(os.Stderr, "Interactive round=%d trial=%d open_us=%d search_us=%d\n", round, trial, visible.Microseconds(), time.Since(start).Microseconds())
			if e = n.chord(controlKey, 'a'); e != nil {
				return e
			}
			if e = n.chord(0xff08); e != nil {
				return e
			}
			if _, e = n.row(mainTitle, decoy); e != nil {
				return e
			}
			if trial == trials-1 {
				// The empty search can still have tag suggestions immediately
				// below it. Wheel over the unobstructed lower list.
				view := n.bounds(n.viewable(mainTitle))
				target := view.Min.Add(view.Size().Div(2))
				target.Y += view.Dy() / 4
				for _, direction := range []byte{5, 4} {
					for range 12 {
						if e = n.click(direction, target); e != nil {
							return e
						}
						if _, shown := n.area(mainTitle, decoy); shown == (direction == 4) {
							break
						}
					}
					if e = n.wait(fmt.Sprintf("first row visibility after wheel %d", direction), func() bool {
						_, shown := n.area(mainTitle, decoy)
						return shown == (direction == 4)
					}); e != nil {
						return e
					}
				}
			}
			if e = n.hide(); e != nil {
				return e
			}
		}
		if e := sampleResident(round, "hidden", owner, host.PID, renderer); e != nil {
			return e
		}
		if e := n.wait("idle release", func() bool { _, e := os.Stat("/proc/" + strconv.Itoa(renderer)); return os.IsNotExist(e) }); e != nil {
			return e
		}
		if e := sampleResident(round, "released", owner, host.PID); e != nil {
			return e
		}
	}
	n.c.check(len(n.c.rows("list", "50", "--metadata", "--json")) == 50, "history changed across wake cycles")
	return n.c.first
}
