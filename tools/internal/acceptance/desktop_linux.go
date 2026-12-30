package acceptance

import (
	"errors"
	"fmt"
	x "github.com/jezek/xgb/xproto"
	"image"
	"os"
	"path/filepath"
	"strings"
	"time"
)

func x11Desktop(scenario string) func(*suite) error {
	return func(s *suite) (err error) {
		if err = require("cc", "pkg-config", s.example("profile_fixture"), s.binary("dzc-desktop")); err != nil {
			return err
		}
		p, err := scratch()
		if err != nil {
			return err
		}
		defer func() { err = errors.Join(err, p.close()) }()
		flags, err := s.command(s.root, p.env, "pkg-config", "--cflags", "--libs", "gtk+-3.0").Output()
		if err != nil {
			return fmt.Errorf("need GTK3 development headers for independent paste target: %w", err)
		}
		editor := filepath.Join(p.dir, "editor")
		src := "tests/fixtures/gtk-entry.c"
		if scenario == "drag" {
			src = "tests/fixtures/gtk-file-receiver.c"
		}
		if err = s.invoke(s.root, p.env, append([]string{"cc", src, "-o", editor}, strings.Fields(string(flags))...)...); err != nil {
			return err
		}
		p.env = append(p.env, "LC_ALL=C.UTF-8")
		return s.xvfb(p, "desktop", editor, scenario)
	}
}

type nativeSession struct {
	*display
	c               *cliCheck
	desktop, editor string
	resident        *child
}

const (
	mainTitle  = "DezirClip"
	quickTitle = "DezirClip 快速粘贴"
	decoy      = "Unmatched picker fixture"
	query      = "pickertest"
	budget     = query + " Orchard budget"
	orchard    = query + " Orchard map"
	downKey    = 0xff54
	f8Key      = 0xffc5
)

func (s *suite) exerciseDesktop(p profile, d *display, editor, mode string) (err error) {
	c := &cliCheck{p: p, s: s, exe: s.binary("dzc"), helper: s.example("profile_fixture")}
	n := &nativeSession{display: d, c: c, desktop: s.binary("dzc-desktop"), editor: editor}
	c.db("init")
	c.call("list", "1", "--json")
	c.db("set", "app.language", "en", "app.silent_start", "true", "app.window_pinned", "true", "app.quick_paste_enabled", "true",
		"app.quick_paste_hotkey", "Alt+C", "app.quick_paste_layout", "list", "app.hotkey", "Ctrl+Shift+F8", "app.update_auto_check", "false")
	capture := false
	interact := n.focusTests
	switch mode {
	case "observe":
		p.env = append(p.env, "DZC_DESKTOP_TIMING=1")
		c.p.env = p.env
		for i := range 48 {
			c.add(fmt.Sprintf("历史样本 %02d English row", i), "text")
		}
		c.add(budget, "text")
		c.add(decoy, "text")
		c.db("set", "app.idle_destroy_enabled", "true", "app.idle_destroy_seconds", "5", "app.compact_mode", "true")
		interact = n.observe
	case "protection":
		capture = true
		interact = n.protect
		c.add(decoy, "text")
		c.db("set", "app.privacy_protection", "true", "app.privacy_protection_custom_rules", "^fixture-private-only-[0-9]{8}$", "app.arrow_key_selection", "true", "app.preview_keyboard_enabled", "false", "app.window_width", "750", "app.window_height", "650")
	case "drag":
		capture = true
		interact = n.fileDrag
		c.add(decoy, "text")
		c.db("set", "app.capture_files", "true", "app.window_width", "650", "app.window_height", "600")
	case "preview":
		c.db("set", "app.compact_mode", "true", "app.arrow_key_selection", "true")
		interact = n.preview
		c.add(decoy, "text")
		c.db("set", "app.preview_opacity", "0", "app.preview_keyboard_enabled", "true", "app.idle_destroy_enabled", "true", "app.idle_destroy_seconds", "5", "app.window_width", "580", "app.window_height", "580")
	case "wake":
		interact = n.wake
		c.add(decoy, "text")
		c.db("set", "app.hotkey", "MButton", "app.idle_destroy_enabled", "false", "app.idle_destroy_seconds", "5")
		p.env = append(p.env, "DEZIRCLIP_DISABLE_LINUX_SERVICES=window_tracker,edge_docking")
		c.p.env = p.env
	case "settings":
		interact = n.settings
		c.add(decoy, "text")
		c.db("set", "app.window_pinned", "false", "app.theme", "retro", "app.search_hotkey", "Ctrl+Alt+V", "app.emoji_panel_enabled", "true", "app.hide_tray_icon", "true", "app.update_channel", "stable", "app.window_width", "720", "app.window_height", "610")
	case "idle":
		c.db("set", "app.screenshot_enabled", "true", "app.screenshot_hotkey", "Ctrl+Shift+A", "app.screenshot_full_hotkey", "Ctrl+Shift+F")
		interact = n.idle
		c.add(decoy, "text")
		c.db("set", "app.window_pinned", "false", "app.idle_destroy_enabled", "true", "app.idle_destroy_seconds", "5")
		p.env = append(p.env, "DEZIRCLIP_DISABLE_LINUX_SERVICES=window_tracker,edge_docking")
		c.p.env = p.env
	case "keyboard", "middle":
		capture = true
		c.add("queue seed", "text")
		c.db("set", "app.persistent", "true", "app.sequential_mode", "true", "app.delete_after_paste", "false")
		if mode == "middle" {
			c.db("set", "app.rich_paste_hotkey", "MButton")
		}
		interact = func() error { return n.hotkeys(mode == "middle") }
	case "focus":
		for _, text := range []string{budget, orchard, decoy} {
			c.add(text, "text")
		}
	default:
		return errors.New("unknown X11 interaction")
	}
	if capture {
		c.call("service", "start", "--json")
	} else {
		c.call("service", "start", "--no-capture", "--json")
	}
	if c.first != nil {
		return c.first
	}
	defer func() {
		if err != nil {
			_ = s.stopService(p.dir, c.exe, p.env)
		}
	}()
	flag := "--minimized"
	if mode == "settings" {
		flag = "--show"
	}
	n.resident, err = s.start(p.dir, p.env, n.desktop, flag)
	if err != nil {
		return err
	}
	defer n.resident.stop()
	if mode != "settings" {
		if err = n.trayItem("Quit", false); err != nil {
			return err
		}
	} else {
		if _, err = n.row(mainTitle, decoy); err != nil {
			return err
		}
	}
	if err = interact(); err != nil {
		return err
	}
	if err = n.trayItem("Quit", true); err != nil {
		return err
	}
	if err = n.resident.wait(s, 10*time.Second); err != nil {
		return err
	}
	c.run(nil, "", 1, c.exe, "service", "status", "--json")
	return c.first
}
func (n *nativeSession) trayItem(name string, click bool) error {
	return tray(n.ctx, n.resident.cmd.Process.Pid, name, click)
}
func (d *display) viewable(title string) x.Window {
	w := d.window(title)
	if w != 0 {
		a, e := x.GetWindowAttributes(d.xc, w).Reply()
		if e == nil && a.MapState == x.MapStateViewable {
			return w
		}
	}
	return 0
}
func (n *nativeSession) wait(what string, check func() bool) error {
	e := until(n.ctx, 9*time.Second, what, func() bool {
		select {
		case <-n.resident.done:
			return true
		default:
			return check()
		}
	})
	select {
	case <-n.resident.done:
		return fmt.Errorf("resident exited during %s: %v", what, n.resident.err)
	default:
	}
	if e != nil {
		for _, id := range []string{"editor1", "editor2", "queue"} {
			if b, err := os.ReadFile(filepath.Join(n.c.p.dir, id)); err == nil {
				losses, payload, _ := strings.Cut(string(b), "\n")
				fmt.Fprintf(os.Stderr, "Test editor %s active=%t losses=%s length=%d first=%t both=%t budget=%t orchard=%t\n", id, n.active() == n.window(id), losses, len(payload), payload == "queue-first", payload == "queue-firstqueue-second", payload == budget, payload == orchard)
			}
		}
		// Synthetic private bus only. Never include editable text in diagnostics.
		for _, app := range n.children(n.registry) {
			for _, f := range n.children(app) {
				fmt.Fprintf(os.Stderr, "Private frame %q, mapped=%t\n", n.name(f), n.viewable(n.name(f)) != 0)
			}
		}
	}
	return e
}
func (n *nativeSession) editorTarget(label, y string) (*child, error) {
	c := n.c
	editor, e := c.s.start(c.p.dir, c.p.env, n.editor, label, label, y)
	if e != nil {
		return nil, e
	}
	if e = n.wait("active "+label, func() bool { return n.received(label, "0\n") }); e != nil {
		editor.stop()
		return nil, e
	}
	return editor, nil
}
func (n *nativeSession) received(label, data string) bool {
	w := n.viewable(label)
	got, e := os.ReadFile(filepath.Join(n.c.p.dir, label))
	return w != 0 && n.active() == w && e == nil && string(got) == data
}
func (a *accessibility) edit(n node) (string, bool) {
	var role uint32
	if a.call(n.ref, accessible+".GetRole", &role) != nil || role != 61 && role != 79 {
		return "", false
	} // TEXT, ENTRY
	var text string
	e := a.call(n.ref, spi+"Text.GetText", &text, int32(0), int32(-1))
	return text, e == nil
}
func (n *nativeSession) area(title, label string) (image.Rectangle, bool) {
	w := n.viewable(title)
	if w == 0 {
		return image.Rectangle{}, false
	}
	frame, ok := n.frame(title)
	if !ok && title == hoverTitle {
		// GTK represents the native flyout under its parent, outside
		// the WM-managed client list.
		rect := n.bounds(w)
		var box image.Rectangle
		_, ok = n.find(n.registry, func(it node) bool {
			if it.name != label || n.state(it.ref)&showing == 0 {
				return false
			}
			box = n.extents(it.ref, 1).Add(rect.Min).Intersect(rect)
			return !box.Empty()
		})
		return box, ok
	}
	if !ok {
		return image.Rectangle{}, false
	}
	win := n.bounds(w)
	var r image.Rectangle
	_, ok = n.find(frame, func(item node) bool {
		if label == "" {
			if _, ok := n.edit(item); !ok {
				return false
			}
		} else if !strings.Contains(item.name, label) {
			return false
		}
		if n.state(item.ref)&showing == 0 {
			return false
		}
		r = n.extents(item.ref, 1).Add(win.Min).Intersect(win)
		return !r.Empty()
	})
	return r, ok
}
func (n *nativeSession) row(title, label string) (image.Point, error) {
	var r image.Rectangle
	e := n.wait(title+" / "+label, func() bool { var ok bool; r, ok = n.area(title, label); return ok })
	return r.Min.Add(r.Max).Div(2), e
}
func (n *nativeSession) field(title, value string) error {
	return n.wait("focused editor in "+title, func() bool {
		frame, ok := n.frame(title)
		if !ok || n.active() != n.viewable(title) {
			return false
		}
		_, ok = n.find(frame, func(item node) bool {
			if n.state(item.ref)&focused == 0 {
				return false
			}
			text, ok := n.edit(item)
			return ok && text == value
		})
		return ok
	})
}

// A deliberate search click must take focus (verified via the active
// window and AT-SPI). Some WMs refocus proxy windows during the transfer.
// Passive paths still require zero FocusOut events.
func (n *nativeSession) afterEdit(id string, explicit int, want string) bool {
	if explicit == 0 {
		return n.received(id, "0\n"+want)
	}
	b, e := os.ReadFile(filepath.Join(n.c.p.dir, id))
	losses, payload, ok := strings.Cut(string(b), "\n")
	return e == nil && ok && losses != "0" && n.active() == n.viewable(id) && n.active() != 0 && payload == want
}
func (n *nativeSession) openPicker(losses int) (image.Point, error) {
	if e := n.chord(altKey, 'c'); e != nil {
		return image.Point{}, e
	}
	pt, e := n.row(quickTitle, decoy)
	if e == nil && !n.afterEdit("editor1", losses, "") {
		state, _ := os.ReadFile(filepath.Join(n.c.p.dir, "editor1"))
		val, t, _ := strings.Cut(string(state), "\n")
		e = fmt.Errorf("opening picker interrupted editing: active=%v losses=%s (expected %d) chars=%d", n.active() == n.window("editor1"), val, losses, len(t))
	}
	return pt, e
}
func (n *nativeSession) focusTests() error {
	first, e := n.editorTarget("editor1", "32")
	if e != nil {
		return e
	}
	defer first.stop()
	started := time.Now()
	pt, e := n.openPicker(0)
	if e != nil {
		return e
	}
	opened := time.Since(started)
	started = time.Now()
	if e = n.click(1, pt); e != nil {
		return e
	}
	delivered := func(label string, count int, want string) error {
		return n.wait("exactly one paste into "+label+" and expected focus history", func() bool {
			return n.viewable(quickTitle) == 0 && n.afterEdit(label, count, want)
		})
	}
	if e = delivered("editor1", 0, decoy); e != nil {
		return e
	}
	fmt.Fprintf(os.Stderr, "Picker ready_us=%d confirmed_us=%d\n", opened.Microseconds(), time.Since(started).Microseconds())
	fmt.Fprintln(os.Stderr, "Passive paste: no focus loss")
	var last string
	for i := 0; i < 2; i++ {
		if e = n.chord(controlKey, 'a'); e != nil {
			return e
		}
		if e = n.chord(0xff08); e != nil {
			return e
		}
		if e = delivered("editor1", i, ""); e != nil {
			return e
		}
		if _, e = n.openPicker(i); e != nil {
			return e
		}
		pt, e = n.row(quickTitle, "")
		if e != nil {
			return e
		}
		if e = n.click(1, pt); e != nil {
			return e
		}
		if e = n.field(quickTitle, ""); e != nil {
			return e
		}
		if e = n.typeText(query); e != nil {
			return e
		}
		if e = n.field(quickTitle, query); e != nil {
			return e
		}
		var a, b image.Rectangle
		if e = n.wait("matching picker rows and absent decoy", func() bool {
			var aOK, bOK bool
			a, aOK = n.area(quickTitle, budget)
			b, bOK = n.area(quickTitle, orchard)
			_, extra := n.area(quickTitle, decoy)
			return aOK && bOK && !extra && a.Min.Y != b.Min.Y
		}); e != nil {
			return e
		}
		if i == 0 {
			last = budget
			if a.Min.Y < b.Min.Y {
				last = orchard
			}
			if e = n.chord(downKey); e != nil {
				return e
			}
			if e = n.field(quickTitle, query); e != nil {
				return e
			}
			if e = n.chord(returnKey); e != nil {
				return e
			}
		} else {
			if last == budget {
				last = orchard
			} else {
				last = budget
			}
			if pt, e = n.row(quickTitle, last); e != nil {
				return e
			}
			if e = n.click(1, pt); e != nil {
				return e
			}
		}
		if e = delivered("editor1", i+1, last); e != nil {
			return e
		}
	}
	if n.viewable(mainTitle) != 0 {
		return errors.New("quick paste spawned main")
	}
	fmt.Fprintln(os.Stderr, "Confirmed picker search, arrow activation and pointer selection")
	if e = n.chord(controlKey, shiftKey, f8Key); e != nil {
		return e
	}
	if _, e = n.row(mainTitle, decoy); e != nil {
		return e
	}
	second, e := n.editorTarget("editor2", "180")
	if e != nil {
		return e
	}
	defer second.stop()
	if pt, e = n.row(mainTitle, decoy); e != nil {
		return e
	}
	if e = n.click(1, pt); e != nil {
		return e
	}
	if e = delivered("editor2", 0, decoy); e != nil {
		return e
	}
	text, e := os.ReadFile(filepath.Join(n.c.p.dir, "editor1"))
	if e != nil || !strings.HasSuffix(string(text), "\n"+last) {
		return errors.New("previous editor changed after target switch")
	}
	if pt, e = n.row(mainTitle, ""); e != nil {
		return e
	}
	if e = n.click(1, pt); e != nil {
		return e
	}
	if e = n.field(mainTitle, ""); e != nil {
		return e
	}
	if e = n.chord('z'); e != nil {
		return e
	}
	return n.field(mainTitle, "z")
}
