//go:build linux

package acceptance

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

func platformScenarios() []scenario {
	return []scenario{
		{"unit", "gtk-patch", "linux", 7, gtkPatch},
		{"integration", "cli-shell", "linux", 4, cliCase(linuxWidgets)},
		{"integration", "cli-encrypted-restore", "linux", 4, encryptedRestore},
		{"integration", "service-move", "linux", 4, cliCase(moveHistory)},
		{"desktop", "kwin-desktop", "linux", 6, kwin},
		{"desktop", "gnome-service", "linux", 6, gnome(false)},
		{"desktop", "gnome-desktop", "linux", 6, gnome(true)},
		{"desktop", "wayland-platform", "linux", 12, func(s *suite) error { return s.wayland("platform") }},
		{"desktop", "wayland-ring", "linux", 6, func(s *suite) error { return s.wayland("ring") }},
		{"desktop", "wayland-settings", "linux", 6, func(s *suite) error { return s.wayland("settings") }},
		{"desktop", "wayland-search", "linux", 6, func(s *suite) error { return s.wayland("search") }},
		{"desktop", "wayland-sequence", "linux", 6, func(s *suite) error { return s.wayland("sequence") }},
		{"desktop", "wayland-privacy", "linux", 6, func(s *suite) error { return s.wayland("privacy") }},
		{"desktop", "wayland-docking", "linux", 6, func(s *suite) error { return s.wayland("docking") }},
		{"desktop", "wayland-items", "linux", 6, func(s *suite) error { return s.wayland("items") }},
		{"desktop", "wayland-edit", "linux", 6, func(s *suite) error { return s.wayland("edit") }},
		{"desktop", "wayland-qr", "linux", 6, func(s *suite) error { return s.wayland("qr") }},
		{"desktop", "wayland-ocr", "linux", 6, func(s *suite) error { return s.wayland("ocr") }},
		{"desktop", "wayland-screenshot", "linux", 6, func(s *suite) error { return s.wayland("screenshot") }},
		{"desktop", "wayland-region", "linux", 6, func(s *suite) error { return s.wayland("region") }},
		{"desktop", "wayland-drop", "linux", 6, func(s *suite) error { return s.wayland("drop") }},
		{"desktop", "wayland-history", "linux", 12, func(s *suite) error { return s.wayland("history") }},
		{"desktop", "x11-platform", "linux", 12, platformX11},
		{"desktop", "x11-service", "linux", 12, serviceX11},
		{"desktop", "x11-idle", "linux", 6, x11Desktop("idle")},
		{"desktop", "x11-observe", "linux", 8, x11Desktop("observe")},
		{"desktop", "x11-preview", "linux", 6, x11Desktop("preview")},
		{"desktop", "x11-wake", "linux", 6, x11Desktop("wake")},
		{"desktop", "x11-settings", "linux", 6, x11Desktop("settings")},
		{"desktop", "x11-drag", "linux", 6, x11Desktop("drag")},
		{"desktop", "x11-protection", "linux", 6, x11Desktop("protection")},
		{"desktop", "x11-focus", "linux", 6, x11Desktop("focus")},
		{"desktop", "x11-hotkeys", "linux", 6, x11Desktop("keyboard")},
		{"desktop", "x11-middle", "linux", 6, x11Desktop("middle")},
		{"desktop", "linux-screenshots", "linux", 10, screenshots},
		{"desktop", "x11-canvas", "linux", 6, func(s *suite) error {
			return s.consumer(true, func(s *suite, p profile, exe string) error {
				return s.xvfb(p, "canvas", exe)
			})
		}},
	}
}

// The shell only creates a disposable compositor and account. GJS runs
// inside that session so the real Shell extension and GTK targets participate.
func gnome(desktop bool) func(*suite) error {
	return func(s *suite) error {
		args := []string{"bash", "scripts/tests/gnome-clipboard.sh", "--cli", s.binary("dzc")}
		if desktop {
			args = append(args, "--desktop", "dzc-desktop")
		} else {
			args = append(args, "--appimage")
		}
		if image := os.Getenv("DZC_GNOME_TEST_IMAGE"); image != "" {
			if err := require("docker"); err != nil {
				return err
			}
			if strings.HasPrefix(image, "-") {
				return errors.New("invalid GNOME fixture image")
			}
			args = append(args, "--image", image)
		} else if err := require("bwrap", "gnome-shell", "gnome-extensions", "gjs", "gsettings", "xvfb-run", "dbus-run-session", "xdotool", "sqlite3"); err != nil {
			return err
		}
		return s.unit("", args...)
	}
}

const privateMarker = "private synthetic clipboard only\n"

func (s *suite) xvfb(p profile, worker string, args ...string) error {
	if err := require("xvfb-run", "dbus-run-session", "openbox", "xclip"); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(p.runtime, "dezirclip-isolated-wayland-fixture"), []byte(privateMarker), 0600); err != nil {
		return err
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	env := append(p.env, "GDK_BACKEND=x11", "XDG_SESSION_TYPE=x11", "MYGO_GPU=0", "GTK_A11Y=atspi", "NO_AT_BRIDGE=0")
	busConf, err := testSessionBus(p)
	if err != nil {
		return err
	}
	env = append(env, "GIO_USE_VFS=local")
	cmd := []string{"xvfb-run", "-a", "-s", "-screen 0 1280x900x24 -nolisten tcp", "dbus-run-session", "--config-file=" + busConf, "--", exe, "--root", s.root, "test", "private-session", worker, s.bin}
	return s.invoke(p.dir, env, append(cmd, args...)...)
}

func init() { privateSession = runSession }
func runSession(s *suite, args []string) error {
	if len(args) == 3 && args[0] == "wayland" {
		return s.compositor(args[1], args[2])
	}
	if len(args) == 2 && args[0] == "wayland-desktop" {
		return s.desktopSession(args[1])
	}
	if len(args) < 2 {
		return errors.New("missing worker")
	}
	dir, err := os.Getwd()
	if err != nil {
		return err
	}
	p := profile{dir: dir, runtime: filepath.Join(dir, "run"), db: filepath.Join(dir, "profile", "history.db"), env: os.Environ()}
	marker, err := os.ReadFile(filepath.Join(p.runtime, "dezirclip-isolated-wayland-fixture"))
	if err != nil || string(marker) != privateMarker || !strings.HasPrefix(dir, "/tmp/dzc-") ||
		os.Getenv("XDG_RUNTIME_DIR") != p.runtime || os.Getenv("DEZIRCLIP_DB_PATH") != p.db ||
		!strings.HasPrefix(os.Getenv("DISPLAY"), ":") || os.Getenv("WAYLAND_DISPLAY") != "" || os.Getenv("DBUS_SESSION_BUS_ADDRESS") == "" {
		return errors.New("expected private Xvfb, D-Bus and synthetic profile")
	}
	s.bin = args[1]
	wm, err := s.start(p.dir, p.env, "openbox", "--sm-disable")
	if err != nil {
		return err
	}
	defer wm.stop()
	d, err := openDisplay(s)
	if err != nil {
		return err
	}
	defer d.close()
	switch args[0] {
	case "desktop":
		if len(args) != 4 {
			return errors.New("missing GTK target or scenario")
		}
		return s.exerciseDesktop(p, d, args[2], args[3])
	case "canvas":
		if len(args) != 3 {
			return errors.New("missing canvas")
		}
		return s.withHistory(p, func() error {
			app, err := s.start(p.dir, p.env, args[2])
			if err != nil {
				return err
			}
			defer app.stop()
			if err = s.canvas(p, d); err != nil {
				return err
			}
			return app.wait(s, 5*time.Second)
		})
	}
	return fmt.Errorf("unknown fixture worker %q", args[0])
}

func (s *suite) canvas(p profile, d *display) error {
	const h = "Self-drawn history fixture"
	const l = "History fixture launcher"
	for _, step := range []struct{ title, action, label string }{
		{h, "wait", "Loaded 40 entries"},
		{h, "click", "Load older entries"},
		{h, "wait", "Loaded 43 entries"},
		{h, "click", "Last row"},
		{h, "wait", "History consumer fixture 00"},
		{h, "paint", "selected row"},
		{h, "click", "Copy selected"},
		{h, "clipboard", "History consumer fixture 00"},
		{h, "click", "Pin selected"},
		{h, "wait", "Pinned · History consumer fixture 00"},
		{h, "search", "no row matches this fixture"},
		{h, "wait", "No history entries"},
		{h, "search", "History consumer fixture 17"},
		{h, "wait", "History consumer fixture 17"},
		{h, "click", "Hold next read"},
		{h, "wait", "Read held for delivery"},
		{h, "click", "Close history"},
		{h, "gone", "closed old history"},
		{l, "click", "Open history"},
		{h, "wait", "Loaded 40 entries"},
		{l, "click", "Deliver retired read"},
		{l, "wait", "Retired read rejected"},
		{h, "wait", "Loaded 40 entries"},
		{l, "click", "Exit fixture"},
	} {
		var err error
		switch step.action {
		case "wait":
			err = d.visible(step.title, step.label)
		case "click":
			err = d.activate(step.title, step.label)
		case "search":
			if err = d.activate(h, "Search history"); err == nil {
				if err = d.chord(controlKey, 'a'); err == nil {
					err = d.typeText(step.label)
				}
			}
		case "paint":
			err = until(s, 6*time.Second, step.label, func() bool { return d.painted(h, 42, 86, 145, 80) })
		case "clipboard":
			err = until(s, 6*time.Second, "native clipboard", func() bool {
				out, e := s.command(p.dir, p.env, "timeout", "2", "xclip", "-o", "-selection", "clipboard").Output()
				return e == nil && string(out) == step.label
			})
		case "gone":
			err = until(s, 6*time.Second, step.label, func() bool { _, ok := d.frame(h); return !ok && d.window(h) == 0 })
		default:
			return errors.New("invalid canvas step")
		}
		if err != nil {
			return fmt.Errorf("%s %s: %w", step.action, step.label, err)
		}
	}
	return nil
}

func testSessionBus(p profile) (string, error) {
	// Leave portal and GVFS activation out of these private sessions.
	// Their FUSE mounts can outlive a stopped test bus and trap the profile.
	services := filepath.Join(p.dir, "dbus-services")
	if err := os.Mkdir(services, 0700); err != nil {
		return "", err
	}
	const a11y = "org.a11y.Bus.service"
	if err := copyOne("/usr/share/dbus-1/services/"+a11y, filepath.Join(services, a11y), 0600); err != nil {
		return "", err
	}
	busConf := filepath.Join(p.dir, "session.conf")
	conf := fmt.Sprintf(`<busconfig><type>session</type><listen>unix:tmpdir=%s</listen><auth>EXTERNAL</auth>
      <servicedir>%s</servicedir><policy context="default"><allow send_destination="*"/><allow receive_sender="*"/><allow own="*"/></policy>
    </busconfig>`, p.dir, services)
	if err := os.WriteFile(busConf, []byte(conf), 0600); err != nil {
		return "", err
	}
	return busConf, nil
}
