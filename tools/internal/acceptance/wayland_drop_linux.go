package acceptance

import (
	"bytes"
	"errors"
	"fmt"
	"github.com/MoeForge/moego/json"
	"github.com/MoeForge/moego/regexp"
	"image"
	"os"
	"slices"
	"strings"
	"time"
)

type offerTrace struct {
	current   string
	enters    int
	copy, uri bool
}

var enteredOffer = regexp.MustCompile(`wl_data_device[@#]\d+\.enter\([^\n]*?(wl_data_offer[@#]\d+)\)`)

func (d *offerTrace) event(line []byte) {
	if !bytes.Contains(line, []byte("wl_data_")) {
		return
	}
	if m := enteredOffer.FindStringSubmatch(string(line)); m != nil {
		*d = offerTrace{current: m[1], enters: d.enters + 1}
	}
	if d.current != "" {
		if bytes.Contains(line, []byte(d.current+".action(1)")) {
			d.copy = true
		}
		if bytes.Contains(line, []byte(d.current+".accept(")) && bytes.Contains(line, []byte(`"text/uri-list"`)) {
			d.uri = true
		}
	}
}
func (t *layerTrace) offer() offerTrace {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.dragOffer
}

type swayNode struct {
	Name     string
	PID      int
	Rect     struct{ X, Y, Width, Height int }
	Nodes    []swayNode
	Floating []swayNode `json:"floating_nodes"`
}

func (n swayNode) locate(pid int) image.Rectangle {
	if n.PID == pid && n.Name == "Fixture File Drag Source" {
		r := n.Rect
		return image.Rect(r.X, r.Y, r.X+r.Width, r.Y+r.Height)
	}
	for _, children := range [][]swayNode{n.Nodes, n.Floating} {
		for _, c := range children {
			if r := c.locate(pid); !r.Empty() {
				return r
			}
		}
	}
	return image.Rectangle{}
}
func (v *waylandView) sourceRect(pid int) image.Rectangle {
	c := v.c
	b, e := c.s.expect(c.p.dir, c.p.env, nil, "swaymsg", "-r", "-t", "get_tree")
	var tree swayNode
	if e != nil || json.Unmarshal(b, &tree) != nil {
		return image.Rectangle{}
	}
	return tree.locate(pid)
}

type dragEvents struct{ over, press, start, data int }

func dragState() dragEvents {
	b, _ := os.ReadFile("/fixture/source-state")
	var state dragEvents
	_, _ = fmt.Sscan(string(b), &state.over, &state.press, &state.start, &state.data)
	return state
}
func (v *waylandView) dropFile(src image.Point) error {
	previous := dragState()
	before := v.offer().enters
	step := 0
	pulse := func(at image.Point) error {
		step = 1 - step
		if e := v.point(at.Add(image.Pt(step*3, 0))); e != nil {
			return e
		}
		return nil
	}
	if e := v.wait("pointer reached drag source", func() bool { return pulse(src) == nil && dragState().over > previous.over }); e != nil {
		return e
	}
	if e := v.pointer("left-down", "button"); e != nil {
		return e
	}
	if e := v.wait("drag source press", func() bool { return dragState().press > previous.press }); e != nil {
		return e
	}
	if e := v.point(src.Sub(image.Pt(28, 0))); e != nil {
		return e
	}
	if e := v.wait("drag source started", func() bool { return dragState().start > previous.start }); e != nil {
		return e
	}
	dst := v.single().Min.Add(image.Pt(125, 175))
	// Wait for acceptance and the selected compositor action on this offer,
	// not just GTK requesting its preferred action.
	if e := v.wait("file offer and negotiated copy", func() bool {
		if pulse(dst) != nil {
			return false
		}
		now := v.offer()
		return now.enters > before && now.copy && now.uri
	}); e != nil {
		return fmt.Errorf("%w (entered=%t copy=%t URI=%t)", e, v.offer().enters > before, v.offer().copy, v.offer().uri)
	}
	if e := v.pointer("left-up", "button"); e != nil {
		return e
	}
	return v.wait("drag data delivered", func() bool { return dragState().data > previous.data })
}
func (v *waylandView) drop() error {
	const file = "/fixture/dzc-desktop 收藏 sample.png"
	const sentinel = "Clipboard before favorite file drop"
	c := v.c
	if e := os.WriteFile(file, fixtureImage(), 0600); e != nil {
		return e
	}
	var renderer string
	if e := v.history(&renderer); e != nil {
		return e
	}
	c.call("clipboard", "write", sentinel, "--mime", "text/plain")
	if e := v.wait("initial clipboard", func() bool { return v.clipboard(sentinel) }); e != nil {
		return e
	}
	for _, key := range []string{"Emoji", "Favorites"} {
		if e := v.press(key); e != nil {
			return e
		}
	}
	if e := v.wait("favorites opened", func() bool { return v.has("Add emoji") }); e != nil {
		return e
	}
	env := append(slices.Clone(c.p.env), "GTK_MODULES=", "NO_AT_BRIDGE=1", "GTK_A11Y=none")
	app, e := c.s.start(c.p.dir, env, "/fixture/editor", file, "/fixture/source-state")
	if e != nil {
		return e
	}
	defer app.stop()
	pid := app.cmd.Process.Pid
	if e = v.wait("independent GTK drag source", func() bool { return !v.sourceRect(pid).Empty() }); e != nil {
		return e
	}
	if _, e = c.s.expect(c.p.dir, env, nil, "swaymsg", fmt.Sprintf("[pid=%d] move position 1056 590", pid)); e != nil {
		return e
	}
	var box image.Rectangle
	if e = v.wait("source outside the layer", func() bool {
		box = v.sourceRect(pid)
		return box.Min == image.Pt(1056, 590) && !box.Empty() && !box.Overlaps(v.single())
	}); e != nil {
		return e
	}
	start := box.Min.Add(box.Size().Div(2))
	if e = v.dropFile(start); e != nil {
		return e
	}
	count := func() int {
		var s string
		var list []json.RawMessage
		if json.Unmarshal([]byte(c.db("setting", "app.emoji_favorites")), &s) != nil || json.Unmarshal([]byte(s), &list) != nil {
			return -1
		}
		return len(list)
	}
	if e = v.wait("one favorite added", func() bool { return count() == 1 }); e != nil {
		return e
	}
	if !v.clipboard(sentinel) {
		return errors.New("dropping into favorites changed clipboard")
	}
	if e = v.press("Back"); e != nil {
		return e
	}
	if e = v.history(&renderer); e != nil {
		return e
	}
	time.Sleep(120 * time.Millisecond)
	if e = v.dropFile(start); e != nil {
		return e
	}
	if e = v.wait("history owns dropped file", func() bool {
		data, e := v.readOffer("text/uri-list")
		return e == nil && slices.Equal(filePaths([]byte(strings.TrimSpace(string(data)))), []string{file})
	}); e != nil {
		return e
	}
	if count() != 1 {
		return errors.New("history drop modified favorites")
	}
	return nil
}
