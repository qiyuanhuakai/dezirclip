package acceptance

import (
	"errors"
	"image"
	"strings"
	"time"
)

func (v *waylandView) ocr() error {
	const (
		result    = "Synthetic OCR clipboard proof 0842"
		toggle    = "Show/Hide OCR Text"
		thumbnail = "Clipboard image thumbnail"
	)
	var renderer string
	if e := v.history(&renderer); e != nil {
		return e
	}
	if e := v.wait("loaded OCR access", func() bool { return v.has(toggle) }); e != nil {
		return e
	}
	if v.contains(result) {
		return errors.New("OCR visible before explicit expansion")
	}
	for _, want := range []bool{true, false} {
		if e := v.press(toggle); e != nil {
			return e
		}
		if e := v.wait("OCR disclosure", func() bool { return v.contains(result) == want }); e != nil {
			return e
		}
	}
	var area image.Rectangle
	if e := v.wait("collapsed image within list viewport", func() bool {
		n, ok := v.controlNamed(thumbnail)
		if !ok {
			return false
		}
		var row image.Rectangle
		for i := len(n.parents) - 1; i >= 0; i-- {
			r := n.parents[i]
			var role string
			if v.call(r, accessible+".GetRoleName", &role) != nil {
				return false
			}
			switch strings.ReplaceAll(role, " ", "") {
			case "listitem":
				row = v.extents(r, 1)
			case "listbox":
				area = row.Intersect(v.extents(r, 1)).Add(v.single().Min)
				return !area.Empty()
			}
		}
		return false
	}); e != nil {
		return e
	}
	if e := v.point(area.Min.Add(area.Size().Div(2))); e != nil {
		return e
	}
	time.Sleep(90 * time.Millisecond)
	if e := v.pointer("right-click", "clicked"); e != nil {
		return e
	}
	if e := v.press("Copy OCR text"); e != nil {
		return e
	}
	return v.wait("clipboard received collapsed OCR text", func() bool { return v.clipboard(result) })
}
