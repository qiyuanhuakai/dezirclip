package acceptance

import (
	"bytes"
	"errors"
	"fmt"
	"github.com/jezek/xgb"
	x "github.com/jezek/xgb/xproto"
	"image"
	"image/png"
	"os"
	"strconv"
	"time"
)

func (d *display) pid(w x.Window) int {
	v := d.property(w, "_NET_WM_PID")
	if len(v) != 4 {
		return -1
	}
	return int(xgb.Get32(v))
}
func (n *nativeSession) drag(from, to image.Point) error {
	if e := n.move(from); e != nil {
		return e
	}
	time.Sleep(80 * time.Millisecond)
	if e := n.input(x.ButtonPress, 1, image.Point{}); e != nil {
		return e
	}
	time.Sleep(80 * time.Millisecond)
	for i := 1; i <= 10; i++ {
		time.Sleep(50 * time.Millisecond)
		if e := n.move(from.Add(to.Sub(from).Mul(i).Div(10))); e != nil {
			return e
		}
	}
	time.Sleep(70 * time.Millisecond)
	return n.input(x.ButtonRelease, 1, image.Point{})
}
func (n *nativeSession) idle() error {
	first, e := n.editorTarget("editor1", "32")
	if e != nil {
		return e
	}
	defer first.stop()
	if n.viewable(mainTitle) != 0 {
		return errors.New("silent launch opened history")
	}
	if e = n.trayItem("Show/Hide", true); e != nil {
		return e
	}
	pt, e := n.row(mainTitle, decoy)
	if e != nil {
		return e
	}
	main := n.viewable(mainTitle)
	renderer := n.pid(main)
	if renderer <= 1 || renderer == n.resident.cmd.Process.Pid {
		return errors.New("expected a distinct renderer")
	}
	if e = n.click(1, pt); e != nil {
		return e
	}
	if e = n.wait("paste into previous editor and hide main", func() bool { return n.viewable(mainTitle) == 0 && n.afterEdit("editor1", 1, decoy) }); e != nil {
		return e
	}
	proc := "/proc/" + strconv.Itoa(renderer)
	if _, e = os.Stat(proc); e != nil {
		return errors.New("renderer died before idle deadline")
	}
	if e = n.wait("renderer release after idle timeout", func() bool {
		_, e := os.Stat(proc)
		return os.IsNotExist(e) && n.bounds(main).Empty()
	}); e != nil {
		return e
	}
	p, c := n.c.p, n.c
	read, e := c.s.command(p.dir, p.env, "timeout", "3", "xclip", "-selection", "clipboard", "-o").Output()
	if e != nil || string(read) != decoy {
		return errors.New("clipboard lost when renderer exited")
	}
	c.db("used-once", decoy)
	if c.first != nil {
		return c.first
	}
	fmt.Fprintln(os.Stderr, "Single use, idle renderer exit and retained clipboard verified")
	// Exercise placement at both extremes and cancel via real keyboard events.
	for _, origin := range []image.Point{{40, 40}, {1240, 860}} {
		if e = n.focus(n.window("editor1")); e != nil {
			return e
		}
		if e = n.move(origin); e != nil {
			return e
		}
		if e = n.chord(altKey, 'c'); e != nil {
			return e
		}
		if pt, e = n.row(quickTitle, ""); e != nil {
			return e
		}
		if e = n.wait("on-screen picker anchored near pointer", func() bool {
			rect := n.bounds(n.viewable(quickTitle))
			edge, gap := rect.Min.X, rect.Min.Y-origin.Y
			if origin.X > 640 {
				edge, gap = 1280-rect.Max.X, origin.Y-rect.Max.Y
			}
			return !rect.Empty() && rect.In(image.Rect(0, 0, 1280, 900)) && edge >= 8 && edge <= 24 && gap >= 8 && gap <= 20
		}); e != nil {
			return fmt.Errorf("%w: at %s got %s", e, origin, n.bounds(n.viewable(quickTitle)))
		}
		if n.active() != n.window("editor1") {
			return errors.New("edge picker stole focus")
		}
		if e = n.click(1, pt); e != nil {
			return e
		}
		if e = n.field(quickTitle, ""); e != nil {
			return e
		}
		if e = n.chord(escapeKey); e != nil {
			return e
		}
		if e = n.wait("cancel preserves target", func() bool { return n.viewable(quickTitle) == 0 && n.afterEdit("editor1", 1, decoy) }); e != nil {
			return e
		}
	}
	if e = n.screenKeys(); e != nil {
		return e
	}
	if e = n.chord(controlKey, shiftKey, f8Key); e != nil {
		return e
	}
	if _, e = n.row(mainTitle, decoy); e != nil {
		return e
	}
	if pid := n.pid(n.viewable(mainTitle)); pid <= 1 || pid == renderer {
		return errors.New("did not restart exactly the expected renderer")
	}
	return nil
}

func (n *nativeSession) capture(size image.Point) (image.Image, error) {
	c := n.c
	var im image.Image
	e := n.wait("actual screenshot clipboard bitmap "+size.String(), func() bool {
		data, e := c.s.command(c.p.dir, c.p.env, "timeout", "2", "xclip", "-selection", "clipboard", "-t", "image/png", "-o").Output()
		if e != nil {
			return false
		}
		im, e = png.Decode(bytes.NewReader(data))
		return e == nil && im.Bounds().Size() == size
	})
	return im, e
}
func (n *nativeSession) screenKeys() error {
	if e := n.chord(controlKey, shiftKey, 'f'); e != nil {
		return e
	}
	full, e := n.capture(image.Pt(1280, 900))
	if e != nil {
		return e
	}

	if e = n.chord(controlKey, shiftKey, 'a'); e != nil {
		return e
	}
	if e = n.wait("selection overlay focus", func() bool {
		w := n.active()
		return w != 0 && w == n.viewable("DezirClip 截图") && n.pid(w) == n.resident.cmd.Process.Pid
	}); e != nil {
		return e
	}
	if e = n.drag(image.Pt(1130, 750), image.Pt(1210, 815)); e != nil {
		return e
	}
	region, e := n.capture(image.Pt(80, 65))
	if e != nil {
		return e
	}
	if region.At(20, 20) != full.At(1150, 770) {
		return errors.New("selection mask leaked into screenshot")
	}
	return nil
}
