package acceptance

import (
	"errors"
	x "github.com/jezek/xgb/xproto"
	"image"
	"os"
	"strconv"
	"time"
)

func (n *nativeSession) hide() error {
	if e := n.press("Hide"); e != nil {
		return e
	}
	return n.wait("manual hide", func() bool { return n.viewable(mainTitle) == 0 })
}
func (n *nativeSession) middleWake() error {
	point := image.Pt(16, 10)
	if e := n.move(point); e != nil {
		return e
	}
	if e := n.input(x.ButtonPress, 2, image.Point{}); e != nil {
		return e
	}
	if e := n.click(1, point); e != nil {
		return e
	}
	time.Sleep(220 * time.Millisecond)
	if n.viewable(mainTitle) != 0 {
		return errors.New("middle hold or unrelated button woke history")
	}
	if e := n.input(x.ButtonRelease, 2, image.Point{}); e != nil {
		return e
	}
	_, e := n.row(mainTitle, decoy)
	return e
}
func (n *nativeSession) wake() error {
	if e := n.trayItem("Show/Hide", true); e != nil {
		return e
	}
	if _, e := n.row(mainTitle, decoy); e != nil {
		return e
	}
	original := n.viewable(mainTitle)
	pid := n.pid(original)
	if pid <= 1 {
		return errors.New("no renderer")
	}
	if e := n.hide(); e != nil {
		return e
	}
	time.Sleep(5500 * time.Millisecond)
	if e := n.middleWake(); e != nil {
		return e
	}
	if n.viewable(mainTitle) != original || n.pid(original) != pid {
		return errors.New("disabled release destroyed renderer")
	}
	n.c.db("set", "app.idle_destroy_enabled", "true")
	if n.c.first != nil {
		return n.c.first
	}
	if e := n.hide(); e != nil {
		return e
	}
	time.Sleep(time.Second)
	if e := n.middleWake(); e != nil {
		return e
	}
	time.Sleep(5 * time.Second)
	if n.viewable(mainTitle) != original || n.pid(original) != pid {
		return errors.New("expired timer replaced active renderer")
	}
	if e := n.hide(); e != nil {
		return e
	}
	if e := n.wait("idle deadline", func() bool { _, e := os.Stat("/proc/" + strconv.Itoa(pid)); return os.IsNotExist(e) }); e != nil {
		return e
	}
	if e := n.middleWake(); e != nil {
		return e
	}
	if replacement := n.pid(n.viewable(mainTitle)); replacement <= 1 || replacement == pid {
		return errors.New("missing replacement renderer")
	}
	return nil
}
