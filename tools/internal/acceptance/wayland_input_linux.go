package acceptance

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"image"
	"io"
	"os"
	"slices"
	"strings"
	"time"
)

const waylandApp = "/fixture/dzc-desktop"
const quickText = "Private dzc-desktop Wayland Quick Paste sample"

type waylandView struct {
	*accessibility
	*layerTrace
	portal   *testPortal
	c        *cliCheck
	resident *child
	mouse    *child
	write    io.WriteCloser
	replies  chan string
}

func (s *suite) nativeWayland(p profile, a *accessibility, worker string) (err error) {
	p.env = append(p.env, "GTK_MODULES=gail:atk-bridge", "LD_LIBRARY_PATH=/fixture/lib")
	c := &cliCheck{s: s, p: p, exe: "/fixture/dzc", helper: "/fixture/profile_fixture"}
	v := waylandView{accessibility: a, layerTrace: &layerTrace{}, c: c}
	if worker == "screenshot" || worker == "region" || worker == "sequence" || worker == "search" || worker == "privacy" {
		err = v.startPortal(worker == "screenshot" || worker == "region")
		if v.portal != nil {
			defer v.portal.bus.Close()
		}
		if err != nil {
			return err
		}
	}
	c.db("init")
	c.call("list", "1", "--json")
	c.db("set", "app.language", "en", "app.window_pinned", "true", "app.update_auto_check", "false", "app.edge_docking", "false", "app.follow_mouse", "false", "app.emoji_panel_enabled", "true")
	editID := c.add(decoy, "text")
	qrID := c.add(quickText, "text")
	if c.first != nil {
		return c.first
	}
	if err = v.startPointer(); err != nil {
		return err
	}
	defer func() { v.write.Close(); v.mouse.stop() }()
	var launch []string
	var run func() error
	switch worker {
	case "privacy":
		c.db("set", "app.privacy_session_hotkey", "Ctrl+Alt+P")
		c.db("watch-privacy")
		c.check(c.db("privacy") == "[false,[]]", "nonempty privacy session at startup")
		launch = []string{"--toggle-privacy"}
		run = v.privacy
	case "docking":
		c.db("set", "app.follow_mouse", "true")
		run = v.docking
	case "items":
		c.call("tag", "add", c.add(taggedText, "text"), "Acceptance tag")
		run = v.items
	case "edit":
		run = func() error { return v.editorConflict(editID) }
	case "qr":
		run = func() error { return v.qrConflict(qrID) }
	case "ocr":
		if _, err = s.oneTest(p.dir, p.env, "/fixture/platform-tests", "wayland::ocr_fixture::seed_private_ocr_result"); err != nil {
			return err
		}
		run = v.ocr
	case "screenshot", "region":
		if err = writePortalFrame(); err != nil {
			return err
		}
		c.db("set", "app.screenshot_enabled", "true")
		c.call("clipboard", "write", "before screen capture", "--mime", "text/plain")
		launch = []string{"--screenshot"}
		if worker == "region" {
			launch[0] = "--screenshot-region"
		}
		run = func() error { return v.captureLaunch(worker == "region") }
	case "drop":
		run = v.drop
	case "settings":
		launch = []string{"--settings"}
		run = v.settings
	case "search":
		c.db("set", "app.show_search_box", "false", "app.search_hotkey", "Ctrl+Alt+NumpadEnter", "app.hotkey", mouseAndMenu)
		launch = []string{"--search"}
		run = v.search
	case "sequence":
		c.db("set", "app.sequential_mode", "true")
		c.call("clipboard", "write", "", "--mime", "text/plain")
		run = v.sequence
	case "ring":
		c.db("set", "app.quick_paste_layout", "ring")
		launch = []string{"--quick-paste"}
		run = v.ring
	default:
		return errors.New("missing desktop case")
	}
	if c.first != nil {
		return c.first
	}
	start := image.Pt(640, 360)
	if worker == "region" {
		start = image.Pt(180, 210)
	}
	if worker == "docking" {
		start = image.Pt(325, 110)
	}
	if err = v.point(start); err != nil {
		return err
	}
	app := s.command(p.dir, append(slices.Clone(p.env), "WAYLAND_DEBUG=client"), append([]string{waylandApp}, launch...)...)
	app.Stdout = v.layerTrace
	app.Stderr = v.layerTrace
	if err = app.Start(); err != nil {
		return err
	}
	v.resident = watch(app)
	defer func() {
		v.resident.stop()
		err = errors.Join(err, c.first, s.stopService(p.dir, c.exe, p.env))
	}()
	return run()
}

func (v *waylandView) startPointer() (err error) {
	c := v.c
	cmd := c.s.command(c.p.dir, c.p.env, "/fixture/platform-tests", "--ignored", "--exact", "wayland::pointer_fixture::move_private_wayland_pointer", "--nocapture")
	cmd.Stderr = os.Stderr
	v.write, err = cmd.StdinPipe()
	if err != nil {
		return err
	}
	pipe, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err = cmd.Start(); err != nil {
		return err
	}
	v.mouse = watch(cmd)
	v.replies = make(chan string, 2)
	go func() {
		defer close(v.replies)
		scan := bufio.NewScanner(pipe)
		for scan.Scan() {
			if i := strings.Index(scan.Text(), "fixture-pointer-"); i >= 0 {
				select {
				case v.replies <- scan.Text()[i:]:
				case <-c.s.Done():
					return
				}
			}
		}
	}()
	if err = v.pointer("", "ready"); err != nil {
		v.mouse.stop()
	}
	return err
}
func (v *waylandView) pointer(request, expected string) error {
	if request != "" {
		if _, err := fmt.Fprintln(v.write, request); err != nil {
			return err
		}
	}
	select {
	case got := <-v.replies:
		if got != "fixture-pointer-"+expected {
			return fmt.Errorf("expected virtual pointer %s but got %q", expected, got)
		}
		return nil
	case <-time.After(4 * time.Second):
		return fmt.Errorf("virtual pointer %s timed out", expected)
	case <-v.ctx.Done():
		return v.ctx.Err()
	}
}
func (v *waylandView) point(p image.Point) error {
	if !p.In(image.Rect(0, 0, 1280, 720)) {
		return fmt.Errorf("offscreen target %v", p)
	}
	return v.pointer(fmt.Sprintf("%d %d 1280 720", p.X, p.Y), "moved")
}
func (v *waylandView) drag(start, end image.Point) error {
	if e := v.point(start); e != nil {
		return e
	}
	time.Sleep(100 * time.Millisecond)
	if e := v.pointer("left-down", "button"); e != nil {
		return e
	}
	time.Sleep(90 * time.Millisecond)
	if start != end {
		if e := v.point(end); e != nil {
			return e
		}
		time.Sleep(100 * time.Millisecond)
	}
	return v.pointer("left-up", "button")
}
func (v *waylandView) keys(args ...string) error {
	c := v.c
	_, e := c.s.expect(c.p.dir, c.p.env, nil, append([]string{"/fixture/wtype"}, args...)...)
	return e
}
func (v *waylandView) wait(label string, ok func() bool) error {
	ctx, cancel := context.WithTimeout(v.ctx, 12*time.Second)
	defer cancel()
	for {
		if ok() {
			return nil
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("waiting for %s, layers %+v: %w", label, v.mapped(), ctx.Err())
		case <-v.resident.done:
			return fmt.Errorf("resident exited during %s: %v", label, v.resident.err)
		case <-time.After(45 * time.Millisecond):
		}
	}
}
func (v *waylandView) controlNamed(label string) (node, bool) {
	return v.find(v.registry, func(n node) bool { return n.name == label && v.state(n.ref)&showing != 0 })
}
func (v *waylandView) has(label string) bool { _, ok := v.controlNamed(label); return ok }
func (v *waylandView) value(n node) string {
	var text string
	_ = v.call(n.ref, spi+"Text.GetText", &text, int32(0), int32(-1))
	return text
}
func (v *waylandView) click(name string, rect image.Rectangle) error {
	var box image.Rectangle
	if e := v.wait("mapped control "+name, func() bool {
		n, ok := v.controlNamed(name)
		if !ok {
			return false
		}
		box = v.extents(n.ref, 1).Add(rect.Min).Intersect(rect)
		return !box.Empty()
	}); e != nil {
		return e
	}
	pt := box.Min.Add(box.Size().Div(2))
	return v.drag(pt, pt)
}

// The previous owner may not offer the requested MIME while polling.
// Keep transient rejections quiet and bound each probe independently.
func (v *waylandView) readOffer(mime string) ([]byte, error) {
	c := v.c
	ctx, cancel := context.WithTimeout(v.ctx, 4*time.Second)
	defer cancel()
	task := *c.s
	task.Context = ctx
	return task.command(c.p.dir, c.p.env, c.exe, "clipboard", "read", "--mime", mime).Output()
}
func (v *waylandView) clipboard(want string) bool {
	b, e := v.readOffer("text/plain;charset=utf-8")
	return e == nil && string(b) == want
}
func (v *waylandView) ring() error {
	center := image.Pt(640, 360)
	full := image.Rect(420, 140, 860, 580)
	expanded := func(r image.Rectangle, why string) error {
		return v.wait(why, func() bool { return v.single() == r && v.has(quickText) })
	}
	if e := expanded(full, "centered quick ring"); e != nil {
		return e
	}
	c := v.c
	keyboard, e := c.s.start(c.p.dir, c.p.env, "/fixture/wtype", "-s", "180000")
	if e != nil {
		return e
	}
	defer keyboard.stop()
	editor, e := c.s.start(c.p.dir, c.p.env, "/fixture/editor", "Focus fixture", "/fixture/typed", "20")
	if e != nil {
		return e
	}
	defer editor.stop()
	const input = "Fixture focus editor"
	if e = v.wait("independent GTK editor", func() bool { return v.has(input) }); e != nil {
		return e
	}
	var text string
	// Return grips are within the movable hub but outside its collapse button.
	for _, edge := range []struct {
		name       string
		drop, grip image.Point
		half, tab  image.Rectangle
	}{
		{"top", image.Pt(640, 12), image.Pt(640, 44), image.Rect(420, 0, 860, 224), image.Rect(608, 0, 672, 18)},
		{"left", image.Pt(12, 360), image.Pt(44, 360), image.Rect(0, 140, 224, 580), image.Rect(0, 328, 18, 392)},
		{"right", image.Pt(1268, 360), image.Pt(1236, 360), image.Rect(1056, 140, 1280, 580), image.Rect(1262, 328, 1280, 392)},
	} {
		if e = v.drag(center, edge.drop); e != nil {
			return e
		}
		if e = expanded(edge.half, "dock "+edge.name); e != nil {
			return e
		}
		if e = v.point(image.Pt(1278, 718)); e != nil {
			return e
		}
		if e = v.wait("tucked "+edge.name+" and editor focused", func() bool {
			if v.single() != edge.tab || v.has(quickText) {
				return false
			}
			n, ok := v.controlNamed(input)
			return ok && v.state(n.ref)&focused != 0
		}); e != nil {
			return e
		}
		text += edge.name + " "
		if e = v.keys(edge.name + " "); e != nil {
			return e
		}
		if e = v.wait("editor input after "+edge.name, func() bool { n, ok := v.controlNamed(input); return ok && v.value(n) == text }); e != nil {
			return e
		}
		if e = v.point(edge.tab.Min.Add(edge.tab.Size().Div(2))); e != nil {
			return e
		}
		if e = expanded(edge.half, "restore "+edge.name); e != nil {
			return e
		}
		if e = v.drag(edge.grip, center); e != nil {
			return e
		}
		if e = expanded(full, "return from "+edge.name); e != nil {
			return e
		}
	}
	if e = v.click(quickText, full); e != nil {
		return e
	}
	return v.wait("copy selected entry and close ring", func() bool { return len(v.mapped()) == 0 && v.clipboard(quickText) })
}
