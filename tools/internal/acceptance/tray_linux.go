package acceptance

import (
	"context"
	"errors"
	"github.com/godbus/dbus/v5"
	"github.com/godbus/dbus/v5/introspect"
	"strings"
	"time"
)

// Exercise the real tray over the private session bus, with no desktop
// extension installed. Only access items owned by the launched resident.
func tray(ctx context.Context, pid int, item string, click bool) error {
	bus, err := dbus.ConnectSessionBus()
	if err != nil {
		return err
	}
	defer bus.Close()
	const base = "/org/ayatana/NotificationItem"
	const status = "org.kde.StatusNotifierItem"
	const menu = "com.canonical.dbusmenu"
	var clicked error
	err = until(ctx, 10*time.Second, "tray "+item, func() bool {
		var names []string
		if bus.BusObject().CallWithContext(ctx, "org.freedesktop.DBus.ListNames", 0).Store(&names) != nil {
			return false
		}
		for _, name := range names {
			var owner uint32
			if !strings.HasPrefix(name, ":") || bus.BusObject().CallWithContext(ctx, "org.freedesktop.DBus.GetConnectionUnixProcessID", 0, name).Store(&owner) != nil || int(owner) != pid {
				continue
			}
			paths := []dbus.ObjectPath{"/StatusNotifierItem"}
			if info, err := introspect.Call(bus.Object(name, base)); err == nil {
				for _, child := range info.Children {
					paths = append(paths, dbus.ObjectPath(base+"/"+child.Name))
				}
			}
			for _, p := range paths {
				obj := bus.Object(name, p)
				var path dbus.ObjectPath
				var state string
				if obj.StoreProperty(status+".Status", &state) != nil || state == "Passive" || obj.StoreProperty(status+".Menu", &path) != nil || !path.IsValid() {
					continue
				}
				m := bus.Object(name, path)
				type layout struct {
					ID       int32
					Props    map[string]dbus.Variant
					Children []dbus.Variant
				}
				var rev uint32
				var root layout
				if m.CallWithContext(ctx, menu+".GetLayout", 0, int32(0), int32(1), []string{"label"}).Store(&rev, &root) != nil {
					continue
				}
				for _, v := range root.Children {
					var child layout
					if v.Store(&child) != nil || child.Props["label"].Value() != item {
						continue
					}
					if click {
						clicked = m.CallWithContext(ctx, menu+".Event", 0, child.ID, "clicked", dbus.MakeVariant(int32(0)), uint32(0)).Err
					}
					return true
				}
			}
		}
		return false
	})
	return errors.Join(err, clicked)
}
