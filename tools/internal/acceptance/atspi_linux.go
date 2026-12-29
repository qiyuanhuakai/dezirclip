package acceptance

import (
	"context"
	"errors"
	"fmt"
	"image"
	"strings"
	"time"

	"github.com/godbus/dbus/v5"
)

const (
	spi        = "org.a11y.atspi."
	accessible = spi + "Accessible"
	showing    = 1 << 25
	sensitive  = 1 << 24
	focused    = 1 << 12
	selected   = 1 << 23
	checked    = 1 << 4
)

type ref struct {
	Dest string
	Path dbus.ObjectPath
}
type accessibility struct {
	ctx      context.Context
	conn     *dbus.Conn
	registry ref
}
type node struct {
	ref
	parents []ref
	name    string
}

func openAccessibility(ctx context.Context) (*accessibility, error) {
	bus, err := dbus.ConnectSessionBus()
	if err != nil {
		return nil, err
	}
	defer bus.Close()
	var address string
	if err = bus.Object("org.a11y.Bus", "/org/a11y/bus").CallWithContext(ctx, "org.a11y.Bus.GetAddress", 0).Store(&address); err != nil {
		return nil, err
	}
	if !strings.HasPrefix(address, "unix:") {
		return nil, errors.New("expected a private accessibility bus")
	}
	conn, err := dbus.Connect(address)
	if err != nil {
		return nil, err
	}
	a := &accessibility{ctx, conn, ref{spi + "Registry", "/org/a11y/atspi/accessible/root"}}
	// Activate the registry before the toolkit exports its first frame.
	var roots []ref
	if err = a.call(a.registry, accessible+".GetChildren", &roots); err != nil {
		conn.Close()
		return nil, err
	}
	return a, nil
}
func (a *accessibility) call(obj ref, method string, dest any, args ...any) error {
	if obj.Dest == "" || !obj.Path.IsValid() {
		return errors.New("invalid accessibility reference")
	}
	ctx, cancel := context.WithTimeout(a.ctx, 2*time.Second)
	defer cancel()
	call := a.conn.Object(obj.Dest, obj.Path).CallWithContext(ctx, method, 0, args...)
	if dest == nil {
		return call.Err
	}
	return call.Store(dest)
}
func (a *accessibility) children(r ref) []ref {
	var children []ref
	_ = a.call(r, accessible+".GetChildren", &children)
	for i, child := range children {
		if child.Dest == "" {
			children[i].Dest = r.Dest
		}
	}
	return children
}
func (a *accessibility) name(r ref) string {
	var v dbus.Variant
	if err := a.call(r, "org.freedesktop.DBus.Properties.Get", &v, accessible, "Name"); err != nil {
		return ""
	}
	name, _ := v.Value().(string)
	return name
}
func (a *accessibility) state(r ref) uint32 {
	var state []uint32
	if a.call(r, accessible+".GetState", &state) == nil && len(state) > 0 {
		return state[0]
	}
	return 0
}
func (a *accessibility) extents(r ref, coord uint32) image.Rectangle {
	var rect struct{ X, Y, W, H int32 }
	if a.call(r, spi+"Component.GetExtents", &rect, coord) != nil || rect.W <= 0 || rect.H <= 0 {
		return image.Rectangle{}
	}
	return image.Rect(int(rect.X), int(rect.Y), int(rect.X+rect.W), int(rect.Y+rect.H))
}
func (a *accessibility) frame(title string) (ref, bool) {
	for _, app := range a.children(a.registry) {
		for _, frame := range a.children(app) {
			if a.name(frame) == title && a.state(frame)&showing != 0 {
				return frame, true
			}
		}
	}
	return ref{}, false
}

// Bound traversals independently of toolkit signal timing and skip stale
// references while a window is closing or replacing a row.
func (a *accessibility) find(root ref, accept func(node) bool) (node, bool) {
	queue := []node{{ref: root}}
	seen := map[ref]bool{}
	for len(queue) > 0 && len(seen) < 3000 && a.ctx.Err() == nil {
		n := queue[0]
		queue = queue[1:]
		if seen[n.ref] {
			continue
		}
		seen[n.ref] = true
		n.name = a.name(n.ref)
		if accept(n) {
			return n, true
		}
		if len(n.parents) >= 40 {
			continue
		}
		parents := append(n.parents[:len(n.parents):len(n.parents)], n.ref)
		for _, child := range a.children(n.ref) {
			queue = append(queue, node{ref: child, parents: parents})
		}
	}
	return node{}, false
}
func (a *accessibility) control(title, label string) (node, bool) {
	f, ok := a.frame(title)
	if !ok {
		return node{}, false
	}
	return a.find(f, func(n node) bool { return n.name == label })
}
func (a *accessibility) visible(title, label string) error {
	err := until(a.ctx, 8*time.Second, title+" / "+label, func() bool { _, ok := a.control(title, label); return ok })
	if err != nil {
		return fmt.Errorf("%w (registry has %d applications)", err, len(a.children(a.registry)))
	}
	return nil
}
