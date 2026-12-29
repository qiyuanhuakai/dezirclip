package acceptance

import (
	"context"
	"errors"
	"fmt"
	"github.com/godbus/dbus/v5"
	"github.com/godbus/dbus/v5/introspect"
	"github.com/godbus/dbus/v5/prop"
	"strings"
	"sync"
	"time"
)

// Used only inside the private PID, network, compositor and D-Bus
// namespaces. This tests the client/portal contract, not user consent or
// real shortcut support on any particular desktop.
const (
	portalName = "org.freedesktop.portal.Desktop"
	portalBase = dbus.ObjectPath("/org/freedesktop/portal/desktop")
	globalKeys = "org.freedesktop.portal.GlobalShortcuts"
	sessionAPI = "org.freedesktop.portal.Session"
)

type options = map[string]dbus.Variant
type portalTrigger struct {
	Id         string
	Properties options
}
type portalSession struct {
	portal   *testPortal
	sender   dbus.Sender
	path     dbus.ObjectPath
	pid      int
	bindings map[string]string
}
type testPortal struct {
	ctx      context.Context
	bus      *dbus.Conn
	mu       sync.Mutex
	shots    *screenshotPortal
	sessions map[dbus.ObjectPath]*portalSession
}

func (v *waylandView) startPortal(capture bool) error {
	b, e := dbus.ConnectSessionBus()
	if e != nil {
		return e
	}
	p := &testPortal{ctx: v.ctx, bus: b, sessions: map[dbus.ObjectPath]*portalSession{}}
	v.portal = p
	var server any = p
	api, version := globalKeys, uint32(1)
	if capture {
		p.shots = &screenshotPortal{server: p}
		server = p.shots
		api = "org.freedesktop.portal.Screenshot"
		version = 2
	}
	if e = b.Export(server, portalBase, api); e != nil {
		return e
	}
	props, e := prop.Export(b, portalBase, prop.Map{api: {"version": {Value: version}}})
	if e != nil {
		return e
	}
	spec := introspect.Interface{Name: api, Methods: introspect.Methods(server), Properties: props.Introspection(api)}
	if !capture {
		spec.Signals = []introspect.Signal{{Name: "Activated", Args: []introspect.Arg{{Type: "o"}, {Type: "s"}, {Type: "t"}, {Type: "a{sv}"}}}}
	}
	info := introspect.Node{Interfaces: []introspect.Interface{prop.IntrospectData, spec}}
	if e = b.Export(introspect.NewIntrospectable(&info), portalBase, "org.freedesktop.DBus.Introspectable"); e != nil {
		return e
	}
	status, e := b.RequestName(portalName, dbus.NameFlagDoNotQueue)
	if e != nil || status != dbus.RequestNameReplyPrimaryOwner {
		return fmt.Errorf("private shortcut portal registration: %v (%d)", e, status)
	}
	return nil
}

func portalPath(sender dbus.Sender, kind string, token dbus.Variant) dbus.ObjectPath {
	id, _ := token.Value().(string)
	owner := strings.ReplaceAll(strings.TrimPrefix(string(sender), ":"), ".", "_")
	return dbus.ObjectPath(fmt.Sprintf("%s/%s/%s/%s", portalBase, kind, owner, id))
}

func (p *testPortal) respond(sender dbus.Sender, args options, result options) (dbus.ObjectPath, *dbus.Error) {
	path := portalPath(sender, "request", args["handle_token"])
	if !path.IsValid() {
		return "", &dbus.ErrMsgInvalidArg
	}
	// The response happens after the request returns its handle.
	time.AfterFunc(35*time.Millisecond, func() {
		if p.ctx.Err() == nil {
			_ = p.bus.Emit(path, "org.freedesktop.portal.Request.Response", uint32(0), result)
		}
	})
	return path, nil
}
func (p *testPortal) CreateSession(sender dbus.Sender, args options) (dbus.ObjectPath, *dbus.Error) {
	path := portalPath(sender, "session", args["session_handle_token"])
	var pid uint32
	if !path.IsValid() || p.bus.BusObject().CallWithContext(p.ctx, "org.freedesktop.DBus.GetConnectionUnixProcessID", 0, string(sender)).Store(&pid) != nil {
		return "", &dbus.ErrMsgInvalidArg
	}
	session := &portalSession{p, sender, path, int(pid), nil}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.sessions[path] != nil {
		return "", &dbus.ErrMsgInvalidArg
	}
	if e := p.bus.Export(session, path, sessionAPI); e != nil {
		return "", dbus.MakeFailedError(e)
	}
	p.sessions[path] = session
	return p.respond(sender, args, options{"session_handle": dbus.MakeVariant(string(path))})
}
func (s *portalSession) Close(sender dbus.Sender) *dbus.Error {
	p := s.portal
	p.mu.Lock()
	defer p.mu.Unlock()
	if sender != s.sender || p.sessions[s.path] != s {
		return &dbus.ErrMsgInvalidArg
	}
	delete(p.sessions, s.path)
	_ = p.bus.Emit(s.path, sessionAPI+".Closed")
	_ = p.bus.Export(nil, s.path, sessionAPI)
	return nil
}
func (p *testPortal) BindShortcuts(sender dbus.Sender, path dbus.ObjectPath, keys []portalTrigger, _ string, args options) (dbus.ObjectPath, *dbus.Error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	s := p.sessions[path]
	if s == nil || s.sender != sender {
		return "", &dbus.ErrMsgInvalidArg
	}
	bindings := map[string]string{}
	var result []portalTrigger
	for _, key := range keys {
		trigger, _ := key.Properties["preferred_trigger"].Value().(string)
		if trigger == "" || key.Id == "" {
			return "", &dbus.ErrMsgInvalidArg
		}
		bindings[strings.ToLower(trigger)] = key.Id
		result = append(result, portalTrigger{key.Id, options{"trigger_description": dbus.MakeVariant(trigger)}})
	}
	s.bindings = bindings
	return p.respond(sender, args, options{"shortcuts": dbus.MakeVariant(result)})
}
func (v *waylandView) bound(key string) (dbus.ObjectPath, string) {
	p := v.portal
	p.mu.Lock()
	defer p.mu.Unlock()
	for path, s := range p.sessions {
		if s.pid == v.resident.cmd.Process.Pid && s.bindings[key] != "" {
			return path, s.bindings[key]
		}
	}
	return "", ""
}
func (v *waylandView) binding(key string, want bool) error {
	return v.wait(fmt.Sprintf("shortcut binding %s=%t", key, want), func() bool { _, id := v.bound(key); return (id != "") == want })
}
func (v *waylandView) activate(key string) error {
	if e := v.binding(key, true); e != nil {
		return e
	}
	path, id := v.bound(key)
	if id == "" {
		return errors.New("shortcut session already closed")
	}
	return v.portal.bus.Emit(portalBase, globalKeys+".Activated", path, id, uint64(1000), options{})
}
