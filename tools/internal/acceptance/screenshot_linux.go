package acceptance

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"

	"github.com/MoeForge/moego/json"
)

func screenshots(s *suite) error {
	p, e := scratch()
	if e != nil {
		return e
	}
	defer p.close()
	t, e := s.rustTests("dzc-platform", "native-screen")
	if e != nil {
		return e
	}
	const name = "screenshot::x11::tests::native_x11_capture_matches_root_pixels"
	for _, depth := range []int{16, 24, 30} {
		env := append(p.env, "XDG_SESSION_TYPE=x11", "DEZIRCLIP_RUN_SCREENSHOT_SMOKE_TESTS=1")
		b, e := s.expect(p.dir, env, nil, "xvfb-run", "-a", "-s", "-screen 0 640x480x"+strconv.Itoa(depth)+" -nolisten tcp", t.exe, "--exact", name, "--nocapture")
		if e != nil {
			return e
		}
		if exactOutput(b, name) != nil || !bytes.Contains(b, []byte("Verified X11 full, region and frozen capture at root depth "+strconv.Itoa(depth))) {
			return fmt.Errorf("missing %d-bit X11 screenshot evidence", depth)
		}
	}
	return s.passivePortal(p)
}

func (s *suite) passivePortal(p profile) error {
	dir := filepath.Join(p.dir, "services")
	marker := filepath.Join(p.dir, "activated")
	conf := filepath.Join(p.dir, "bus.conf")
	if e := os.Mkdir(dir, 0700); e != nil {
		return e
	}
	config := fmt.Sprintf(`<busconfig><type>session</type><listen>unix:tmpdir=%s</listen><auth>EXTERNAL</auth><servicedir>%s</servicedir>
 <policy context="default"><allow send_destination="*"/><allow receive_sender="*"/><allow own="*"/></policy></busconfig>`, p.dir, dir)
	if e := os.WriteFile(conf, []byte(config), 0600); e != nil {
		return e
	}
	const name = "org.freedesktop.portal.Desktop"
	env := append(p.env, "XDG_SESSION_TYPE=wayland", "WAYLAND_DISPLAY=wayland-fixture")
	for _, installed := range []bool{false, true} {
		reason := "extension_unavailable"
		if installed {
			reason = "backend_unavailable"
			file := "[D-BUS Service]\nName=" + name + "\nExec=/usr/bin/touch " + marker + "\n"
			if e := os.WriteFile(filepath.Join(dir, name+".service"), []byte(file), 0600); e != nil {
				return e
			}
		}
		out, e := s.expect(p.dir, env, nil, "dbus-run-session", "--config-file="+conf, "--", s.binary("dzc"), "capabilities", "--json")
		if e != nil {
			return e
		}
		var report struct {
			Native bool `json:"native_wayland"`
			Window struct {
				Requestable bool `json:"screenshot_requestable"`
				Screenshot  struct {
					Availability struct{ Status, Reason string }
				}
			} `json:"window_interactions"`
		}
		if e = json.Unmarshal(out, &report); e != nil {
			return e
		}
		got := report.Window.Screenshot.Availability
		_, e = os.Stat(marker)
		if !report.Native || report.Window.Requestable != installed || got.Status != "unsupported" || got.Reason != reason || !errors.Is(e, os.ErrNotExist) {
			return fmt.Errorf("portal discovery must be accurate and passive (installed=%v)", installed)
		}
	}
	return nil
}
