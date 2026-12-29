package acceptance

import (
	"context"
	"errors"
	"fmt"
	"image"
	"time"

	"github.com/jezek/xgb"
	x "github.com/jezek/xgb/xproto"
	"github.com/jezek/xgb/xtest"
)

type display struct {
	*accessibility
	xc    *xgb.Conn
	root  x.Window
	atoms map[string]x.Atom
	keys  map[uint32]byte
}

func openDisplay(ctx context.Context) (*display, error) {
	conn, err := xgb.NewConn()
	if err != nil {
		return nil, err
	}
	keep := false
	defer func() {
		if !keep {
			conn.Close()
		}
	}()
	if err = xtest.Init(conn); err != nil {
		return nil, err
	}
	setup := x.Setup(conn)
	d := &display{xc: conn, root: setup.DefaultScreen(conn).Root, atoms: map[string]x.Atom{}, keys: map[uint32]byte{}}
	keys, err := x.GetKeyboardMapping(conn, setup.MinKeycode, byte(setup.MaxKeycode-setup.MinKeycode+1)).Reply()
	if err != nil {
		return nil, err
	}
	for i, v := range keys.Keysyms {
		if i%int(keys.KeysymsPerKeycode) == 0 && v != 0 {
			if _, seen := d.keys[uint32(v)]; !seen {
				d.keys[uint32(v)] = byte(int(setup.MinKeycode) + i/int(keys.KeysymsPerKeycode))
			}
		}
	}
	for _, name := range []string{"_NET_SUPPORTING_WM_CHECK", "_NET_CLIENT_LIST", "_NET_ACTIVE_WINDOW", "_NET_WM_NAME", "_NET_WM_PID", "_NET_WM_STATE", "_NET_WM_STATE_ABOVE", "UTF8_STRING"} {
		a, err := x.InternAtom(conn, false, uint16(len(name)), name).Reply()
		if err != nil {
			return nil, err
		}
		d.atoms[name] = a.Atom
	}
	if err = until(ctx, 10*time.Second, "private window manager", func() bool {
		const key = "_NET_SUPPORTING_WM_CHECK"
		owned := d.property(d.root, key)
		if len(owned) != 4 {
			return false
		}
		return string(d.property(x.Window(xgb.Get32(owned)), key)) == string(owned)
	}); err != nil {
		return nil, err
	}
	d.accessibility, err = openAccessibility(ctx)
	if err != nil {
		return nil, err
	}
	keep = true
	return d, nil
}
func (d *display) close() { d.conn.Close(); d.xc.Close() }
func (d *display) property(w x.Window, name string) []byte {
	r, err := x.GetProperty(d.xc, false, w, d.atoms[name], x.AtomAny, 0, 65536).Reply()
	if err != nil {
		return nil
	}
	return r.Value
}
func (d *display) active() x.Window {
	data := d.property(d.root, "_NET_ACTIVE_WINDOW")
	if len(data) != 4 {
		return 0
	}
	return x.Window(xgb.Get32(data))
}
func (d *display) window(name string) x.Window {
	if name == hoverTitle {
		// Override-redirect windows do not appear in _NET_CLIENT_LIST.
		if tree, e := x.QueryTree(d.xc, d.root).Reply(); e == nil {
			for _, w := range tree.Children {
				// A GTK popover uses the executable name and shares the
				// parent's X client resource space. Tooltips and hidden
				// helper windows must not be mistaken for the preview.
				title := string(d.property(w, "_NET_WM_NAME"))
				mask := x.Window(x.Setup(d.xc).ResourceIdMask)
				if title == name || title == "dzc-desktop" && w&^mask == d.window(mainTitle)&^mask && d.bounds(w).Dx() >= 280 {
					if a, e := x.GetWindowAttributes(d.xc, w).Reply(); e == nil && a.MapState == x.MapStateViewable && a.OverrideRedirect {
						return w
					}
				}
			}
		}
	}
	data := d.property(d.root, "_NET_CLIENT_LIST")
	for len(data) >= 4 {
		w := x.Window(xgb.Get32(data))
		data = data[4:]
		if string(d.property(w, "_NET_WM_NAME")) == name {
			return w
		}
	}
	return 0
}
func (d *display) focus(w x.Window) error {
	if d.active() == w {
		return nil
	}
	e := x.ClientMessageEvent{Window: w, Format: 32, Type: d.atoms["_NET_ACTIVE_WINDOW"],
		Data: x.ClientMessageDataUnionData32New([]uint32{2, 0, 0, 0, 0})}
	if err := x.SendEventChecked(d.xc, false, d.root, x.EventMaskSubstructureRedirect|x.EventMaskSubstructureNotify, string(e.Bytes())).Check(); err != nil {
		return err
	}
	return until(d.ctx, 3*time.Second, "active fixture window", func() bool { return d.active() == w })
}
func (d *display) bounds(w x.Window) image.Rectangle {
	g, err := x.GetGeometry(d.xc, x.Drawable(w)).Reply()
	if err != nil {
		return image.Rectangle{}
	}
	p, err := x.TranslateCoordinates(d.xc, w, d.root, 0, 0).Reply()
	if err != nil {
		return image.Rectangle{}
	}
	return image.Rect(0, 0, int(g.Width), int(g.Height)).Add(image.Pt(int(p.DstX), int(p.DstY)))
}
func (d *display) input(kind, code byte, p image.Point) error {
	return xtest.FakeInputChecked(d.xc, kind, code, 0, d.root, int16(p.X), int16(p.Y), 0).Check()
}
func (d *display) move(p image.Point) error { return d.input(x.MotionNotify, 0, p) }
func (d *display) click(button byte, p image.Point) error {
	if err := d.move(p); err != nil {
		return err
	}
	if err := d.input(x.ButtonPress, button, image.Point{}); err != nil {
		return err
	}
	if err := d.input(x.ButtonRelease, button, image.Point{}); err != nil {
		return err
	}
	time.Sleep(100 * time.Millisecond)
	return nil
}

const (
	controlKey = 0xffe3
	shiftKey   = 0xffe1
	altKey     = 0xffe9
	escapeKey  = 0xff1b
	returnKey  = 0xff0d
)

func (d *display) chord(symbols ...uint32) (err error) {
	for _, k := range symbols {
		code := d.keys[k]
		if code == 0 {
			return fmt.Errorf("missing X11 key %x", k)
		}
		if err = d.input(x.KeyPress, code, image.Point{}); err != nil {
			return err
		}
		defer func() { err = errors.Join(err, d.input(x.KeyRelease, code, image.Point{})) }()
	}
	return nil
}
func (d *display) typeText(value string) error {
	for _, r := range value {
		var err error
		if r >= 'A' && r <= 'Z' {
			err = d.chord(shiftKey, uint32(r-'A'+'a'))
		} else {
			err = d.chord(uint32(r))
		}
		if err != nil {
			return err
		}
	}
	return nil
}

func (d *display) point(w x.Window, n node) (image.Point, bool) {
	win := d.bounds(w)
	rect := d.extents(n.ref, 1)
	if win.Empty() || rect.Empty() || w != d.active() {
		return image.Point{}, false
	}
	clip := win.Sub(win.Min)
	for i, r := range n.parents {
		if i == 0 {
			continue
		}
		box := d.extents(r, 1)
		if cut := clip.Intersect(box); !cut.Empty() {
			clip = cut
		}
	}
	item := rect.Intersect(clip)
	if !item.Empty() {
		return win.Min.Add(item.Min.Add(item.Max).Div(2)), true
	}
	x0, x1 := max(rect.Min.X, clip.Min.X), min(rect.Max.X, clip.Max.X)
	if x0 < x1 {
		button := byte(5)
		if rect.Min.Y < clip.Min.Y {
			button = 4
		}
		_ = d.click(button, win.Min.Add(image.Pt((x0+x1)/2, (clip.Min.Y+clip.Max.Y)/2)))
	}
	return image.Point{}, false
}
func (d *display) activate(title, label string) error {
	var p image.Point
	if err := until(d.ctx, 8*time.Second, "enabled "+title+" / "+label, func() bool {
		w := d.window(title)
		if w == 0 || d.focus(w) != nil {
			return false
		}
		n, ok := d.control(title, label)
		if !ok || d.state(n.ref)&sensitive == 0 {
			return false
		}
		p, ok = d.point(w, n)
		return ok
	}); err != nil {
		return err
	}
	return d.click(1, p)
}
func (d *display) painted(title string, r, g, b byte, count int) bool {
	w := d.window(title)
	if w == 0 {
		return false
	}
	bounds := d.bounds(w)
	im, err := x.GetImage(d.xc, x.ImageFormatZPixmap, x.Drawable(w), 0, 0, uint16(bounds.Dx()), uint16(bounds.Dy()), 0xffffffff).Reply()
	if err != nil || len(im.Data) != bounds.Dx()*bounds.Dy()*4 {
		return false
	}
	for y := 0; y < bounds.Dy(); y += 4 {
		for i := y * bounds.Dx() * 4; i < (y+1)*bounds.Dx()*4; i += 16 {
			if im.Data[i] == b && im.Data[i+1] == g && im.Data[i+2] == r {
				count--
				if count <= 0 {
					return true
				}
			}
		}
	}
	return false
}
