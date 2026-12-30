package acceptance

import (
	"errors"
	"fmt"
	"github.com/MoeForge/moego/json"
	"github.com/godbus/dbus/v5"
	"image"
	"strings"
	"time"
)

func (v *waylandView) launch(args ...string) error {
	c := v.c
	_, e := c.s.expect(c.p.dir, c.p.env, nil, append([]string{waylandApp}, args...)...)
	return e
}
func (v *waylandView) setting(key, expected string) bool {
	var got string
	return json.Unmarshal([]byte(v.c.db("setting", "app."+key)), &got) == nil && expected == got
}

// Scroll using the seat, then click the live bounds. GTK may replace an
// accessible during animation; never hold its reference across a scroll.
func (v *waylandView) press(labels ...string) error {
	var pt image.Point
	var scrollErr error
	var last image.Rectangle
	var stableSince time.Time
	var observed image.Rectangle
	var scrolls int
	settled := func(bounds image.Rectangle) bool {
		if last != bounds {
			// Hover can reveal a floating toolbar, and moving off a card
			// can trigger another layout. Stabilize under the real pointer.
			if scrollErr = v.point(pt); scrollErr != nil {
				return true
			}
			last, stableSince = bounds, time.Now()
			return false
		}
		return time.Since(stableSince) >= 240*time.Millisecond
	}
	e := v.wait("control "+strings.Join(labels, "/"), func() bool {
		rect := v.single()
		if rect.Empty() {
			return false
		}
		for _, label := range labels {
			target, ok := v.find(v.registry, func(n node) bool {
				return n.name == label && v.state(n.ref)&(focusable|sensitive) == focusable|sensitive
			})
			if !ok {
				continue
			}
			r := v.extents(target.ref, 1)
			if r.Empty() {
				continue
			}
			pt = rect.Min.Add(r.Min).Add(r.Size().Div(2))
			observed = r
			top := rect.Min.Y
			// Collapsing a settings section and inertial scrolling can carry
			// another button through the fixed header. Do not treat its
			// transient y-coordinate as evidence of a title-bar control.
			switch label {
			case "Hide", "Back", "Settings", "Tags", "Emoji", "Favorites":
				if pt.In(rect) && v.state(target.ref)&showing != 0 {
					return settled(r.Add(rect.Min))
				}
			default:
				top += 68
			}
			// The fixed notification row can cover the lowest 35 px when
			// entering Settings after a manual copy. GTK still reports
			// partly clipped controls as showing, including the covered center.
			if pt.Y >= top && pt.Y < rect.Max.Y-44 && pt.In(rect) && v.state(target.ref)&showing != 0 {
				return settled(r.Add(rect.Min))
			}
			last = image.Rectangle{}
			// Use a single detent when close to the viewport. Two full
			// detents can alternate past a small target at high scroll speeds.
			wheel := "scroll 1"
			if pt.Y < top {
				wheel = "scroll -1"
				if pt.Y < top-rect.Dy()/2 {
					wheel = "scroll -2"
				}
			} else if pt.Y > rect.Max.Y+rect.Dy()/2 {
				wheel = "scroll 2"
			}
			if scrollErr = v.point(rect.Min.Add(rect.Size().Div(2))); scrollErr != nil {
				return true
			}
			if scrollErr = v.pointer(wheel, "scrolled"); scrollErr != nil {
				return true
			}
			scrolls++
			time.Sleep(280 * time.Millisecond)
			break
		}
		return false
	})
	if e != nil || scrollErr != nil {
		return fmt.Errorf("last control bounds %v after %d scrolls: %w", observed, scrolls, errors.Join(e, scrollErr))
	}
	if e = v.drag(pt, pt); e != nil {
		return e
	}
	time.Sleep(220 * time.Millisecond)
	return nil
}
func (v *waylandView) hide() error {
	if e := v.press("Hide"); e != nil {
		return e
	}
	return v.wait("history and pointer probe hidden", func() bool { return len(v.mapped()) == 0 && !v.has(decoy) })
}
func (v *waylandView) history(renderer *string) error {
	return v.wait("live history with same renderer", func() bool {
		layers := v.mapped()
		if len(layers) != 1 || layers[0].name != "DezirClip MyGo" || v.single().Empty() {
			return false
		}
		n, ok := v.controlNamed(decoy)
		if !ok {
			return false
		}
		if *renderer == "" {
			*renderer = n.Dest
		}
		return n.Dest == *renderer
	})
}
func (v *waylandView) settings() error {
	var renderer string
	for i := 0; i < 2; i++ {
		if i > 0 {
			if e := v.hide(); e != nil {
				return e
			}
			if e := v.launch("--settings"); e != nil {
				return e
			}
		}
		if e := v.wait("settings opened", func() bool { return v.has("General") }); e != nil {
			return e
		}
		if e := v.press("Back"); e != nil {
			return e
		}
		if e := v.history(&renderer); e != nil {
			return e
		}
	}
	return nil
}
func (v *waylandView) search() error {
	var renderer string
	for i, trigger := range []string{"cold", "resident", "ctrl+alt+kp_enter", "ctrl+alt+menu"} {
		if i > 0 {
			if e := v.hide(); e != nil {
				return e
			}
		}
		if i == 1 {
			if e := v.launch("--search"); e != nil {
				return e
			}
		} else if i > 1 {
			if e := v.activate(trigger); e != nil {
				return e
			}
		}
		if e := v.history(&renderer); e != nil {
			return e
		}
		if i != 3 {
			if e := v.wait(trigger+" search focused", func() bool {
				_, ok := v.find(v.registry, func(n node) bool {
					return (n.name == "Search clipboard..." || n.name == "Search clipboard…") && v.state(n.ref)&(focused|showing) == focused|showing
				})
				return ok
			}); e != nil {
				return e
			}
		}
	}
	if !v.setting("show_search_box", "false") || !v.setting("hotkey", mouseAndMenu) {
		return errors.New("search modified saved preferences")
	}
	return nil
}

const mouseAndMenu = "MouseMiddle\nCtrl+Alt+ContextMenu"

func (v *waylandView) sequence() error {
	var renderer string
	if e := v.history(&renderer); e != nil {
		return e
	}
	for _, key := range []string{"Settings", "Clipboard", "Back"} {
		if e := v.press(key); e != nil {
			return e
		}
	}
	if !v.setting("sequential_mode", "true") {
		return errors.New("sequential preference lost")
	}
	if e := v.binding("alt+v", true); e != nil {
		return e
	}
	c := v.c
	samples := []string{"dzc-desktop Queue A 中文😀", "dzc-desktop Queue B 日本語"}
	for _, payload := range samples {
		if _, e := c.s.expect(c.p.dir, c.p.env, []byte(payload), c.exe, "clipboard", "write", "-", "--mime", "text/plain"); e != nil {
			return e
		}
		if e := v.wait("capture queue item", func() bool { return v.has(payload) }); e != nil {
			return e
		}
	}
	if e := v.hide(); e != nil {
		return e
	}
	keyboard, e := c.s.start(c.p.dir, c.p.env, "/fixture/wtype", "-s", "180000")
	if e != nil {
		return e
	}
	defer keyboard.stop()
	editor, e := c.s.start(c.p.dir, c.p.env, "/fixture/editor", "Sequential paste fixture", "/fixture/received", "20")
	if e != nil {
		return e
	}
	defer editor.stop()
	input := func(want string) error {
		return v.wait("focused editor text and caret", func() bool {
			n, ok := v.controlNamed("Fixture focus editor")
			if !ok || v.state(n.ref)&focused == 0 || v.value(n) != want {
				return false
			}
			var pos dbus.Variant
			return v.call(n.ref, "org.freedesktop.DBus.Properties.Get", &pos, spi+"Text", "CaretOffset") == nil && pos.Value() == int32(len([]rune(want)))
		})
	}
	if e = input(""); e != nil {
		return e
	}
	if e = v.activate("alt+v"); e != nil {
		return e
	}
	if e = input(samples[0]); e != nil {
		return e
	}
	time.Sleep(300 * time.Millisecond)
	if e = v.launch("--paste-next"); e != nil {
		return e
	}
	both := strings.Join(samples, "")
	if e = input(both); e != nil {
		return e
	}
	time.Sleep(300 * time.Millisecond)
	if !v.clipboard(samples[1]) {
		return errors.New("sequential paste changed clipboard")
	}
	if e = v.launch("--show"); e != nil {
		return e
	}
	if e = v.history(&renderer); e != nil {
		return e
	}
	if e = v.click(samples[1], v.single()); e != nil {
		return e
	}
	return input(both + samples[1])
}
