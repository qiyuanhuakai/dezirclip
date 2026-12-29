package acceptance

import (
	"errors"
	"fmt"
	"image"
	"strings"
	"time"
)

func (v *waylandView) clickWidget(match func(node) bool) error {
	var pt image.Point
	if e := v.wait("actionable control", func() bool {
		l := v.single()
		_, ok := v.find(v.registry, func(n node) bool {
			if !match(n) || v.state(n.ref)&(showing|sensitive) != showing|sensitive {
				return false
			}
			b := v.extents(n.ref, 1).Add(l.Min).Intersect(l)
			if b.Empty() {
				return false
			}
			pt = b.Min.Add(b.Size().Div(2))
			return true
		})
		return ok
	}); e != nil {
		return e
	}
	return v.drag(pt, pt)
}

func (v *waylandView) editorConflict(id string) error {
	var renderer string
	if e := v.history(&renderer); e != nil {
		return e
	}
	keyboard, e := v.c.s.start(v.c.p.dir, v.c.p.env, "/fixture/wtype", "-s", "120000")
	if e != nil {
		return e
	}
	defer keyboard.stop()
	editable := func(expected string) func(node) bool {
		return func(n node) bool {
			text, ok := v.edit(n)
			return ok && text == expected
		}
	}
	content := func(text string) bool {
		_, ok := v.find(v.registry, func(n node) bool { return editable(text)(n) && v.state(n.ref)&showing != 0 })
		return ok
	}
	draft := func(text, next string) error {
		pt, e := v.rowCenter(text, decoy)
		if e != nil {
			return e
		}
		if e = v.point(pt); e != nil {
			return e
		}
		if e = v.clickWidget(func(n node) bool {
			if n.name != "Edit Item Content" {
				return false
			}
			for i := len(n.parents) - 1; i >= 3; i-- {
				root := n.parents[i]
				_, ok := v.find(root, func(row node) bool { return row.name == text || row.name == decoy })
				if ok {
					r := v.extents(root, 1).Add(v.single().Min)
					return r.In(v.single()) && r.Dy() < 150
				}
			}
			return false
		}); e != nil {
			return e
		}
		if e = v.clickWidget(editable(text)); e != nil {
			return e
		}
		if e = v.keys("-s", "120", "-M", "ctrl", "-k", "a", "-m", "ctrl", next); e != nil {
			return e
		}
		return v.wait("new draft", func() bool { return content(next) })
	}
	const concurrent = "Private fixture concurrent edit"
	const unsaved = "Private fixture draft kept after conflict"
	if e = draft(decoy, unsaved); e != nil {
		return e
	}
	v.c.call("edit", id, concurrent)
	if e = v.press("Save"); e != nil {
		return e
	}
	if e = v.wait("editor conflict", func() bool { return v.contains("This entry changed while you were editing") }); e != nil {
		return e
	}
	if !content(unsaved) || v.c.call("get", id, "--raw") != concurrent {
		return errors.New("conflict lost local draft or independent edit")
	}
	if e = v.press("Cancel"); e != nil {
		return e
	}
	if e = draft(concurrent, decoy); e != nil {
		return e
	}
	if e = v.press("Save"); e != nil {
		return e
	}
	return v.wait("reopened draft committed", func() bool { return v.c.call("get", id, "--raw") == decoy && !v.has("Save") })
}

func (v *waylandView) qrConflict(id string) error {
	var renderer string
	if e := v.history(&renderer); e != nil {
		return e
	}
	const changed = "Private QR source changed after preview"
	const before = "private-original-clipboard"
	c := v.c
	if _, e := c.s.expect(c.p.dir, c.p.env, []byte(before), "wl-copy", "--type", "text/plain"); e != nil {
		return e
	}
	if e := v.wait("original owner", func() bool { return v.clipboard(before) && v.has(before) }); e != nil {
		return e
	}
	dialog := func() (node, bool) {
		return v.find(v.registry, func(n node) bool {
			if n.name != "QR code" {
				return false
			}
			var role string
			return v.call(n.ref, accessible+".GetRoleName", &role) == nil && role == "dialog"
		})
	}
	ready := func(key string) func(node) bool {
		return func(n node) bool {
			if !strings.EqualFold(n.name, key) || v.state(n.ref)&sensitive == 0 {
				return false
			}
			for _, r := range n.parents {
				if v.name(r) == "QR code" {
					return true
				}
			}
			return false
		}
	}
	enabled := func() bool {
		_, ok := v.find(v.registry, ready("Copy SVG"))
		return ok
	}
	for i, label := range []string{quickText, changed} {
		pt, e := v.rowCenter(label, quickText)
		if e != nil {
			return e
		}
		if e = v.point(pt); e != nil {
			return e
		}
		time.Sleep(85 * time.Millisecond)
		if e = v.pointer("right-click", "clicked"); e != nil {
			return e
		}
		if e = v.press("QR code"); e != nil {
			return e
		}
		if e = v.wait("QR preview and current source", func() bool {
			d, ok := dialog()
			if !ok {
				return false
			}
			_, ok = v.find(d.ref, func(n node) bool { return strings.Contains(n.name, label) })
			return ok && enabled()
		}); e != nil {
			_, dialogOK := dialog()
			return fmt.Errorf("QR pass %d dialog=%t enabled=%t source=%t old=%t sentinel=%t: %w", i, dialogOK, enabled(), v.contains(label), v.contains(quickText), v.contains(before), e)
		}
		if i == 0 {
			c.call("edit", id, changed)
		}
		if e = v.clickWidget(ready("Copy SVG")); e != nil {
			return e
		}
		if i == 0 {
			if e = v.wait("rejected outdated QR", func() bool { return v.contains("Could not copy this QR code") && !enabled() }); e != nil {
				return e
			}
			if !v.clipboard(before) {
				return errors.New("stale QR modified the clipboard")
			}
		} else if e = v.wait("fresh QR copy and controls ready", func() bool {
			data, e := v.readOffer("text/plain;charset=utf-8")
			return e == nil && strings.Contains(string(data), "<svg") && enabled()
		}); e != nil {
			return e
		}
		if e = v.clickWidget(ready("Close")); e != nil {
			return e
		}
		if e = v.wait("QR dialog dismissed", func() bool { _, ok := dialog(); return !ok }); e != nil {
			return e
		}
	}
	return nil
}
