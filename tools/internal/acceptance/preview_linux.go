package acceptance

import (
	"errors"
	"fmt"
	"github.com/jezek/xgb"
	x "github.com/jezek/xgb/xproto"
	"image"
	"os"
	"strconv"
	"strings"
	"time"
)

const hoverTitle = "DezirClip 悬浮预览"
const pinnedTitle = "DezirClip 固定预览"

func (n *nativeSession) checkOpacity(w x.Window, percent int) bool {
	r := n.bounds(w)
	if r.Dx() < 16 || r.Dy() < 16 {
		return false
	}
	im, e := x.GetImage(n.xc, x.ImageFormatZPixmap, x.Drawable(w), 0, 0, uint16(r.Dx()), uint16(r.Dy()), 0xffffffff).Reply()
	if e != nil || im.Depth != 32 || len(im.Data) != r.Dx()*r.Dy()*4 {
		return false
	}
	actual := int(im.Data[((r.Dy()-8)*r.Dx()+r.Dx()/2)*4+3])
	delta := actual - (percent*255+50)/100
	if delta < -2 || delta > 2 {
		return false
	}
	for i := 5; i < r.Dy()-5; i++ {
		for j := 5; j < r.Dx()-5; j++ {
			if im.Data[(i*r.Dx()+j)*4+3] >= 220 {
				return true
			}
		}
	}
	return false
}
func (n *nativeSession) previewAction(title string, labels ...string) error {
	var area image.Rectangle
	e := n.wait("control "+strings.Join(labels, "/"), func() bool {
		for _, label := range labels {
			if r, ok := n.area(title, label); ok {
				area = r
				return true
			}
		}
		return false
	})
	if e != nil {
		return e
	}
	return n.click(1, area.Min.Add(area.Max).Div(2))
}
func (n *nativeSession) setPreview(title string, level int) (int, error) {
	var slider image.Rectangle
	if e := n.wait("opacity control", func() bool { var ok bool; slider, ok = n.area(title, "Background opacity"); return ok }); e != nil {
		return 0, e
	}
	y := slider.Min.Y + slider.Dy()/2
	if e := n.drag(image.Pt(slider.Min.X+slider.Dx()/2, y), image.Pt(slider.Min.X+slider.Dx()*level/100, y)); e != nil {
		return 0, e
	}
	var saved int
	e := n.wait("drag commits opacity and repaints", func() bool {
		var err error
		saved, err = strconv.Atoi(strings.Trim(n.c.db("setting", "app.preview_opacity"), "\""))
		return err == nil && saved-level < 12 && saved-level > -12 && n.checkOpacity(n.viewable(title), saved)
	})
	if e != nil {
		return 0, fmt.Errorf("%w (wanted %d saved %d)", e, level, saved)
	}
	return saved, nil
}
func (d *display) above(w x.Window) bool {
	v := d.property(w, "_NET_WM_STATE")
	for len(v) >= 4 {
		if x.Atom(xgb.Get32(v)) == d.atoms["_NET_WM_STATE_ABOVE"] {
			return true
		}
		v = v[4:]
	}
	return false
}
func (n *nativeSession) preview() error {
	if e := n.trayItem("Show/Hide", true); e != nil {
		return e
	}
	p, e := n.row(mainTitle, decoy)
	if e != nil {
		return e
	}
	main := n.viewable(mainTitle)
	renderer := n.pid(main)
	if main == 0 || renderer <= 1 {
		return errors.New("missing renderer")
	}
	if e = n.focus(main); e != nil {
		return e
	}
	if e = n.move(p); e != nil {
		return e
	}
	hover := func(opacity int) error {
		return n.wait("visible preview with readable foreground and matching opacity", func() bool {
			w := n.viewable(hoverTitle)
			return w != 0 && n.active() == main && !p.In(n.bounds(w)) && n.checkOpacity(w, opacity)
		})
	}
	if e = hover(0); e != nil {
		return e
	}
	saved, e := n.setPreview(hoverTitle, 40)
	if e != nil {
		return e
	}
	if e = n.previewAction(hoverTitle, "Close preview"); e != nil {
		return e
	}
	if e = n.wait("hover close preserved keyboard target", func() bool { return n.viewable(hoverTitle) == 0 && n.active() == main }); e != nil {
		return e
	}
	if e = n.move(image.Pt(1, 1)); e != nil {
		return e
	}
	time.Sleep(160 * time.Millisecond)
	if e = n.move(p); e != nil {
		return e
	}
	if e = hover(saved); e != nil {
		return e
	}
	if e = n.previewAction(hoverTitle, "Pin this preview"); e != nil {
		return e
	}
	var pin x.Window
	if e = n.wait("resident pinned preview", func() bool {
		pin = n.viewable(pinnedTitle)
		return pin != 0 && n.pid(pin) == n.resident.cmd.Process.Pid && n.above(pin) && n.checkOpacity(pin, saved)
	}); e != nil {
		return e
	}
	if e = n.previewAction(mainTitle, "Hide"); e != nil {
		return e
	}
	if e = n.wait("pinned preview outlives renderer", func() bool {
		_, err := os.Stat("/proc/" + strconv.Itoa(renderer))
		return os.IsNotExist(err) && n.viewable(pinnedTitle) == pin
	}); e != nil {
		return e
	}
	if _, e = n.setPreview(pinnedTitle, 75); e != nil {
		return e
	}
	visible := func() bool {
		f, ok := n.frame(pinnedTitle)
		if !ok || n.viewable(pinnedTitle) != pin {
			return false
		}
		_, ok = n.find(f, func(t node) bool {
			if strings.Contains(t.name, decoy) {
				return true
			}
			value, ok := n.edit(t)
			return ok && strings.Contains(value, decoy)
		})
		return ok
	}
	if e = n.wait("pinned content", visible); e != nil {
		return e
	}
	c := n.c
	c.call("privacy", "on")
	if e = n.wait("privacy removes pinned text", func() bool { return n.viewable(pinnedTitle) == pin && !visible() }); e != nil {
		return e
	}
	c.call("privacy", "off")
	if c.first != nil {
		return c.first
	}
	if n.viewable(pinnedTitle) != pin || visible() {
		return errors.New("pinned preview restored content without consent")
	}
	if e = n.previewAction(pinnedTitle, "Retry", "Refresh state"); e != nil {
		return e
	}
	if e = n.wait("explicit restore of original pinned item", visible); e != nil {
		return e
	}
	if e = n.previewAction(pinnedTitle, "Close preview"); e != nil {
		return e
	}
	return n.wait("close pinned preview", func() bool { return n.viewable(pinnedTitle) == 0 })
}
