package acceptance

import (
	"bytes"
	"github.com/MoeForge/moego/regexp"
	"image"
	"strconv"
	"strings"
	"sync"
)

// Layer-shell windows don't appear in swaymsg's toplevel tree. Track the
// geometry the compositor actually configured and the buffer committed by
// the client. Ignore keyboards, selections, text, data and unknown objects.
type layerTrace struct {
	mu        sync.Mutex
	partial   []byte
	layers    map[string]*wlLayer
	popups    int
	popup     image.Rectangle
	shots     shotTrace
	dragOffer offerTrace
	relative  motionCounts
}
type wlLayer struct {
	role, name                                      string
	anchor, top, right, bottom, left, width, height int
	pending, attached, visible                      bool
	rect                                            image.Rectangle
}

var (
	popupConfigure = regexp.MustCompile(`xdg_popup[@#]\d+\.configure\((-?\d+), (-?\d+), (\d+), (\d+)\)`)
	newLayer       = regexp.MustCompile(`zwlr_layer_shell_v1[@#]\d+\.get_layer_surface\(new id (zwlr_layer_surface_v1[@#]\d+), (wl_surface[@#]\d+), [^"]*?, "([^"\n\[]+)`)
	surfaceCalls   = regexp.MustCompile(`(wl_surface[@#]\d+|zwlr_layer_surface_v1[@#]\d+)\.(attach|commit|destroy|set_anchor|set_margin|configure)\(([^)]*)\)`)
)

func (t *layerTrace) Write(buf []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	n := len(buf)
	for len(buf) > 0 {
		line, rest, ok := bytes.Cut(buf, []byte{'\n'})
		if len(t.partial)+len(line) <= 16384 {
			t.partial = append(t.partial, line...)
		}
		if ok {
			t.observe(t.partial)
			t.partial = t.partial[:0]
		}
		buf = rest
	}
	return n, nil
}
func (t *layerTrace) observe(line []byte) {
	t.dragOffer.event(line)
	if bytes.Contains(line, []byte("Screenshot selector ready")) {
		t.shots.ready++
	}
	if bytes.Contains(line, []byte("unsupported_capability")) || bytes.Contains(line, []byte("ScreenshotUnavailable")) {
		t.shots.denied++
	}
	if bytes.Contains(line, []byte("zwp_relative_pointer_v1")) {
		switch {
		case bytes.Contains(line, []byte(".get_relative_pointer(")):
			t.relative.start++
		case bytes.Contains(line, []byte(".relative_motion(")):
			t.relative.moved++
		case bytes.Contains(line, []byte(".destroy()")):
			t.relative.stop++
		}
	}
	if !bytes.Contains(line, []byte("surface")) {
		if bytes.Contains(line, []byte("xdg_popup")) && bytes.Contains(line, []byte(".configure(")) {
			if m := popupConfigure.FindStringSubmatch(string(line)); m != nil {
				x, _ := strconv.Atoi(m[1])
				y, _ := strconv.Atoi(m[2])
				w, _ := strconv.Atoi(m[3])
				h, _ := strconv.Atoi(m[4])
				t.popup = image.Rect(x, y, x+w, y+h)
				t.popups++
			}
		}
		return
	}
	if bytes.Contains(line, []byte("get_layer_surface(")) {
		if g := newLayer.FindStringSubmatch(string(line)); g != nil {
			if t.layers == nil {
				t.layers = make(map[string]*wlLayer)
			}
			t.layers[g[2]] = &wlLayer{role: g[1], name: g[3]}
		}
	}
	if len(t.layers) == 0 {
		return
	}
	g := surfaceCalls.FindStringSubmatch(string(line))
	if g == nil {
		return
	}
	for surface, l := range t.layers {
		if g[1] != l.role && g[1] != surface {
			continue
		}
		integer := func(i int) int {
			fields := strings.Split(g[3], ",")
			if len(fields) <= i {
				return 0
			}
			v, _ := strconv.Atoi(strings.TrimSpace(fields[i]))
			return v
		}
		switch g[2] {
		case "destroy":
			delete(t.layers, surface)
		case "set_anchor":
			l.anchor = integer(0)
		case "set_margin":
			l.top, l.right, l.bottom, l.left = integer(0), integer(1), integer(2), integer(3)
		case "configure":
			l.width, l.height = integer(1), integer(2)
		case "attach":
			l.pending = true
			l.attached = strings.HasPrefix(g[3], "wl_buffer")
		case "commit":
			if l.pending {
				l.visible = l.attached
				l.pending = false
			}
			x, y := (1280-l.width)/2, (720-l.height)/2
			if l.anchor&4 != 0 {
				x = l.left
			} else if l.anchor&8 != 0 {
				x = 1280 - l.width - l.right
			}
			if l.anchor&1 != 0 {
				y = l.top
			} else if l.anchor&2 != 0 {
				y = 720 - l.height - l.bottom
			}
			l.rect = image.Rect(x, y, x+l.width, y+l.height)
		}
	}
}
func (t *layerTrace) mapped() []wlLayer {
	t.mu.Lock()
	defer t.mu.Unlock()
	var result []wlLayer
	for _, l := range t.layers {
		if l.visible {
			result = append(result, *l)
		}
	}
	return result
}
func (t *layerTrace) single() image.Rectangle {
	live := t.mapped()
	if len(live) == 1 && live[0].anchor != 15 {
		return live[0].rect
	}
	return image.Rectangle{}
}
