package acceptance

import (
	"errors"
	"fmt"
	"image"
	"time"
)

func (v *waylandView) general(key, label, value string, renderer *string) error {
	if e := v.press("Settings"); e != nil {
		return e
	}
	if _, ok := v.find(v.registry, func(n node) bool { return n.name == label }); !ok {
		if e := v.press("General"); e != nil {
			return e
		}
	}
	if e := v.press(label); e != nil {
		return e
	}
	if e := v.wait("saved "+label, func() bool { return v.setting(key, value) }); e != nil {
		return e
	}
	if _, ok := v.find(v.registry, func(n node) bool { return n.name == "Silent Start" || n.name == "Restart as Admin" }); ok {
		return errors.New("unsupported setting visible on Wayland")
	}
	if e := v.press("Back"); e != nil {
		return e
	}
	return v.history(renderer)
}

func (v *waylandView) docking() error {
	var renderer string
	var previous image.Rectangle
	for i, pos := range []image.Point{{325, 110}, {850, 620}, {325, 110}, {850, 620}, {325, 110}} {
		if i > 0 {
			if e := v.hide(); e != nil {
				return e
			}
			if e := v.point(pos); e != nil {
				return e
			}
			if e := v.launch(); e != nil {
				return e
			}
		}
		if e := v.history(&renderer); e != nil {
			return e
		}
		if e := v.wait(fmt.Sprintf("history pointer placement %d", i), func() bool {
			b := v.single()
			if i == 4 {
				return b == previous
			}
			y := pos.Y + 12
			if i%2 == 1 {
				y = pos.Y - b.Dy() - 12
			}
			return !b.Empty() && b.Min == image.Pt(pos.X-b.Dx()/2, y)
		}); e != nil {
			return e
		}
		previous = v.single()
		if i == 3 {
			if e := v.general("follow_mouse", "Follow Mouse Position", "false", &renderer); e != nil {
				return e
			}
		}
	}
	if e := v.moveHistory("", true); e != nil {
		return e
	}
	if e := v.general("edge_docking", "Edge Docking", "true", &renderer); e != nil {
		return e
	}
	for _, edge := range []string{"top", "left", "right"} {
		if e := v.moveHistory(edge, false); e != nil {
			return e
		}
	}
	if e := v.general("edge_docking", "Edge Docking", "false", &renderer); e != nil {
		return e
	}
	return v.moveHistory("", false)
}

type motionCounts struct{ start, moved, stop int }

func (t *layerTrace) motions() motionCounts {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.relative
}
func (v *waylandView) moveHistory(edge string, batched bool) error {
	original := v.single()
	if original.Empty() {
		return errors.New("expected one visible layer")
	}
	position := func(pt image.Point) bool { return v.single() == original.Sub(original.Min).Add(pt) }
	move := func(delta image.Point) error {
		return v.pointer(fmt.Sprintf("relative %d %d", delta.X, delta.Y), "moved")
	}
	held := image.Pt(original.Min.X+46, 8)
	released := held
	if batched {
		released.X += 18
	}
	if edge == "top" {
		released.Y = 0
	}
	size := image.Pt(76, 16)
	if edge == "left" || edge == "right" {
		size = image.Pt(16, 76)
		released = image.Pt(0, 96)
		held = image.Pt(8, 96)
		if edge == "right" {
			released.X = 1280 - original.Dx()
			held.X = released.X - 8
		}
	}
	grab := func(origin image.Point, fast bool) error {
		if e := v.point(origin.Add(image.Pt(45, 24))); e != nil {
			return e
		}
		time.Sleep(110 * time.Millisecond)
		before := v.motions()
		cmd, ack := "left-down", "button"
		if fast {
			cmd, ack = "relative-press 24 0", "pressed-with-motion"
		}
		if e := v.pointer(cmd, ack); e != nil {
			return e
		}
		var fail error
		e := v.wait("relative pointer active", func() bool {
			now := v.motions()
			if now.start > before.start && now.moved > before.moved {
				return true
			}
			fail = move(image.Point{})
			return fail != nil
		})
		return errors.Join(e, fail)
	}
	travel := func(from, to image.Point) error {
		if e := move(to.Sub(from)); e != nil {
			return e
		}
		return v.wait("drag to "+to.String(), func() bool { return position(to) })
	}
	if e := grab(original.Min, batched); e != nil {
		return e
	}
	last := original.Min
	if batched {
		last.X += 24
		if e := v.wait("motion in press dispatch", func() bool { return position(last) }); e != nil {
			return e
		}
	}
	forward, back := original.Min.Add(image.Pt(68, 0)), original.Min.Add(image.Pt(46, 0))
	for _, pt := range []image.Point{forward, back, held} {
		if e := travel(last, pt); e != nil {
			return e
		}
		last = pt
	}
	release := func(end image.Point, fast bool) error {
		stops := v.motions().stop
		cmd, ack := "left-up", "button"
		if fast {
			cmd, ack = "relative-release 18 0 29 0", "released-with-motion"
		}
		if e := v.pointer(cmd, ack); e != nil {
			return e
		}
		return v.wait("pointer released at "+end.String(), func() bool { return v.motions().stop > stops && position(end) })
	}
	if e := release(released, batched); e != nil {
		return e
	}
	if !v.has(decoy) {
		return errors.New("history prematurely tucked")
	}
	if e := v.point(image.Pt(1279, 719)); e != nil {
		return e
	}
	if edge != "" {
		if e := v.wait("tucked "+edge+" edge", func() bool { return v.single().Size() == size && !v.has(decoy) }); e != nil {
			return e
		}
		tab := v.single()
		mid := released.Add(original.Size().Div(2))
		if edge == "top" {
			mid.Y = 8
		} else if edge == "left" {
			mid.X = 8
		} else {
			mid.X = 1272
		}
		if !mid.In(tab) {
			return errors.New("edge tab misplaced")
		}
		if e := v.point(mid); e != nil {
			return e
		}
		if e := v.wait("restored "+edge, func() bool { return position(released) && v.has(decoy) }); e != nil {
			return e
		}
	} else {
		time.Sleep(540 * time.Millisecond)
		if !position(released) || !v.has(decoy) {
			return errors.New("parked with docking disabled")
		}
	}
	if e := grab(released, false); e != nil {
		return e
	}
	if e := travel(released, original.Min); e != nil {
		return e
	}
	if e := release(original.Min, false); e != nil {
		return e
	}
	if e := v.point(image.Pt(1279, 719)); e != nil {
		return e
	}
	time.Sleep(180 * time.Millisecond)
	if v.single() != original {
		return errors.New("drag moved after release")
	}
	return nil
}
