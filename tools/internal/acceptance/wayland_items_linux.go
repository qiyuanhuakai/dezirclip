package acceptance

import (
	"errors"
	"image"
	"slices"
	"strings"
	"time"
)

const taggedText = "Private dzc-desktop tagged Wayland history"

func (t *layerTrace) lastPopup() (image.Rectangle, int) {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.popup, t.popups
}
func (v *waylandView) contains(text string) bool {
	_, ok := v.find(v.registry, func(n node) bool { return strings.Contains(n.name, text) })
	return ok
}
func (v *waylandView) rowCenter(text ...string) (image.Point, error) {
	var pt image.Point
	e := v.wait("visible history row", func() bool {
		f, ok := v.frame(mainTitle)
		if !ok {
			return false
		}
		target, ok := v.find(f, func(n node) bool {
			if !slices.Contains(text, n.name) {
				got, ok := v.edit(n)
				if !ok || !slices.Contains(text, strings.TrimSpace(got)) {
					return false
				}
			}
			return v.state(n.ref)&showing != 0
		})
		if !ok {
			return false
		}
		r := v.extents(target.ref, 1)
		screen := v.single()
		pt = screen.Min.Add(r.Min).Add(r.Size().Div(2))
		return !r.Empty() && pt.In(screen)
	})
	return pt, e
}
func (v *waylandView) previewText(label string) bool {
	pin, ok := v.controlNamed("Pin this preview")
	if !ok || len(pin.parents) < 3 {
		return false
	}
	_, ok = v.find(pin.parents[2], func(n node) bool {
		if strings.Contains(n.name, label) {
			return true
		}
		text, ok := v.edit(n)
		return ok && strings.Contains(text, label)
	})
	return ok
}
func (v *waylandView) items() error {
	var renderer string
	if e := v.history(&renderer); e != nil {
		return e
	}
	if e := v.point(image.Pt(1260, 716)); e != nil {
		return e
	}
	for _, label := range []string{decoy, quickText} {
		pt, e := v.rowCenter(label)
		if e != nil {
			return e
		}
		_, before := v.lastPopup()
		if e = v.point(pt); e != nil {
			return e
		}
		var popup image.Rectangle
		if e = v.wait("content-bound GTK preview", func() bool {
			r, count := v.lastPopup()
			if count <= before || r.Empty() || r.Dx() >= 560 || !v.previewText(label) {
				return false
			}
			popup = r
			return true
		}); e != nil {
			return e
		}
		if label == quickText {
			if e = v.point(v.single().Min.Add(popup.Min).Add(popup.Size().Div(2))); e != nil {
				return e
			}
			time.Sleep(660 * time.Millisecond)
			if !v.previewText(label) {
				return errors.New("moving pointer inside popup dismissed it")
			}
		}
	}
	if e := v.point(image.Pt(1279, 719)); e != nil {
		return e
	}
	if e := v.wait("hover preview dismissed", func() bool { return !v.has("Pin this preview") }); e != nil {
		return e
	}
	if e := v.press("Tags"); e != nil {
		return e
	}
	if e := v.wait("first tag with no unrelated rows", func() bool { return v.contains("Search tagged entries") && !v.has(decoy) }); e != nil {
		return e
	}
	pt, e := v.rowCenter(taggedText)
	if e != nil {
		return e
	}
	if e = v.drag(pt, pt); e != nil {
		return e
	}
	if e = v.wait("no target tag copy and manual paste feedback", func() bool {
		return v.contains("Copied. Paste manually in the destination app.") && v.contains(taggedText) && v.clipboard(taggedText)
	}); e != nil {
		return e
	}
	if e = v.press("Back"); e != nil {
		return e
	}
	if e = v.history(&renderer); e != nil {
		return e
	}
	if e = v.press("Settings"); e != nil {
		return e
	}
	if e = v.press("Clipboard"); e != nil {
		return e
	}
	if e = v.wait("available paste modes and explanation", func() bool {
		return v.contains("Copy from DezirClip, then paste in the destination app.") && v.contains("Sequential Paste Mode")
	}); e != nil {
		return e
	}
	if v.contains("Use Win+V Shortcut") || v.contains("Paste with Format Hotkey") {
		return errors.New("unsupported Wayland commands visible")
	}
	if e = v.press("Clipboard"); e != nil {
		return e
	}
	if e = v.wait("clipboard section closed before selecting Tools", func() bool {
		return !v.contains("Sequential Paste Mode")
	}); e != nil {
		return e
	}
	if e = v.press("Tools"); e != nil {
		return e
	}
	if e = v.wait("expanded Tools section with quick paste choices", func() bool {
		return v.contains("Double ring") && v.contains("Open Quick Paste")
	}); e != nil {
		return e
	}
	if e = v.press("Open Quick Paste"); e != nil {
		return e
	}
	const hint = "Select an item to copy it, then paste in the target app."
	var area image.Rectangle
	if e = v.wait("copy-only picker", func() bool {
		n, ok := v.controlNamed(hint)
		if !ok || len(n.parents) < 3 {
			return false
		}
		size := v.extents(n.parents[2], 1).Size()
		for _, l := range v.mapped() {
			if l.rect.Size() == size {
				area = l.rect
				return true
			}
		}
		return false
	}); e != nil {
		return e
	}
	time.Sleep(350 * time.Millisecond)
	n, _ := v.controlNamed(hint)
	if len(n.parents) < 3 {
		return errors.New("lost picker")
	}
	b, ok := v.find(n.parents[2], func(x node) bool {
		return x.name == quickText && v.state(x.ref)&(showing|focusable|sensitive) == showing|focusable|sensitive
	})
	if !ok {
		return errors.New("no picker action")
	}
	box := v.extents(b.ref, 1).Add(area.Min).Intersect(area)
	pt = box.Min.Add(box.Size().Div(2))
	if box.Empty() {
		return errors.New("picker action outside picker")
	}
	if e = v.drag(pt, pt); e != nil {
		return e
	}
	if e = v.wait("manual quick copy and picker dismissed", func() bool { return !v.has(hint) && v.clipboard(quickText) }); e != nil {
		return e
	}
	if e = v.press("Back"); e != nil {
		return e
	}
	return v.history(&renderer)
}
