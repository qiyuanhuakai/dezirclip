package acceptance

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"
)

func (s *suite) waylandDesktop(p profile, worker string) error {
	cfg, e := testSessionBus(p)
	if e != nil {
		return e
	}
	return s.invoke(p.dir, append(p.env, "GIO_USE_VFS=local"), "dbus-run-session", "--config-file="+cfg, "--", "/fixture/dev", "test", "private-session", "wayland-desktop", worker)
}

func (s *suite) desktopSession(worker string) (err error) {
	p := profile{dir: "/fixture", runtime: "/fixture/run", db: "/fixture/profile/history.db"}
	marker, e := os.ReadFile(p.runtime + "/dezirclip-isolated-wayland-fixture")
	if e != nil || string(marker) != privateMarker || os.Getenv("XDG_RUNTIME_DIR") != p.runtime || os.Getenv("DISPLAY") != "" ||
		!strings.HasPrefix(os.Getenv("WAYLAND_DISPLAY"), "wayland-") || os.Getenv("DBUS_SESSION_BUS_ADDRESS") == "" || os.Getenv("HOME") != "/home/fixture" {
		return errors.New("expected private Wayland fixture with a session bus")
	}
	p.env = append(os.Environ(), "DEZIRCLIP_DB_PATH="+p.db, "XDG_DATA_HOME=/fixture/data", "XDG_CONFIG_HOME=/fixture/config", "XDG_CACHE_HOME=/fixture/cache")
	a, err := openAccessibility(s)
	if err != nil {
		return err
	}
	defer a.conn.Close()
	switch worker {
	case "ring", "drop", "screenshot", "region", "ocr", "edit", "qr", "items", "docking", "privacy", "settings", "search", "sequence":
		return s.nativeWayland(p, a, worker)
	case "kwin":
		if err = s.waylandCapabilities(p, "wlr"); err != nil {
			return err
		}
		if err = s.roundTrips(p); err != nil {
			return err
		}
		return s.waylandHistory(p, a)
	case "history":
		return s.waylandHistory(p, a)
	default:
		return errors.New("unknown Wayland desktop case")
	}
}

func (s *suite) waylandHistory(p profile, a *accessibility) (err error) {
	const cli = "/fixture/dzc"
	const app = "/fixture/dzc-desktop"
	const seed = "Synthetic Wayland cold history row"
	const captured = "Synthetic Wayland external clipboard"
	if _, err = s.expect(p.dir, p.env, nil, cli, "add", seed); err != nil {
		return err
	}
	resident, err := s.start(p.dir, p.env, app)
	if err != nil {
		return err
	}
	defer func() { resident.stop(); err = errors.Join(err, s.stopService(p.dir, cli, p.env)) }()
	find := func(text string) (node, bool) {
		return a.find(a.registry, func(n node) bool { return strings.Contains(n.name, text) && a.state(n.ref)&showing != 0 })
	}
	var original string
	check := func(label string) error {
		return until(s, 12*time.Second, "visible "+label, func() bool {
			n, ok := find(label)
			if ok && original == "" {
				original = n.Dest
			}
			return ok && n.Dest == original
		})
	}
	if err = check(seed); err != nil {
		return err
	}
	for i := 0; i < 2; i++ {
		if _, err = s.expect(p.dir, p.env, nil, app, "--show"); err != nil {
			return err
		}
		if err = check(seed); err != nil {
			return err
		}
	}
	if _, err = s.expect(p.dir, p.env, []byte(captured), "wl-copy", "--type", "text/plain"); err != nil {
		return err
	}
	// Live captures may be RAM-only. Verify the compositor's source and
	// the visible desktop row, without assuming the CLI's persisted scope.
	read, e := s.expect(p.dir, p.env, nil, "wl-paste", "--no-newline")
	if e != nil || !bytes.Equal(read, []byte(captured)) {
		return errors.New("external owner did not offer expected bytes")
	}
	if err = check(captured); err != nil {
		return err
	}
	fmt.Fprintln(os.Stderr, "Verified cold history, repeated launch and live Wayland clipboard capture")
	return nil
}
