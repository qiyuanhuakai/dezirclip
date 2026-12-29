package main

import (
	"context"
	"github.com/MoeForge/moego/json"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/dezirclip/clients/go/client"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/controls"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/patterns"
)

// The desktop tool manages the per-account extension. Only the Host knows
// whether new copies are actually reaching the history.
type nativeGnomeSetup struct {
	state                     string
	busy, confirming, explain bool
}

func (n *nativeMain) gnomeAvailable() bool {
	report := n.waylandPlatform
	return n.session != nil && (n.clipboardImport || n.clipboardMonitoring) &&
		report != nil && report.Wayland != nil && report.Wayland.Failure == "data_control_unavailable"
}

func (n *nativeMain) refreshGnomeSetup() {
	if !n.gnomeAvailable() || n.gnomeSetup.busy {
		return
	}
	if n.clipboardMonitoring {
		n.gnomeSetup = nativeGnomeSetup{state: "enabled"}
		return
	}
	n.runGnomeSetup("status")
}

func (n *nativeMain) runGnomeSetup(action string) {
	n.gnomeSetup.confirming = false
	if n.window == nil || n.gnomeSetup.busy || !n.gnomeAvailable() {
		return
	}
	window := n.window
	n.gnomeSetup.busy = true
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
		defer cancel()
		raw, err := client.PackageTool(ctx, "gnome-clipboard-"+action)
		var state string
		if err != nil || json.Unmarshal(raw, &state) != nil {
			state = "failed"
		}
		window.Update(func() {
			if window.IsDestroyed() || window != n.window {
				return
			}
			explain := action == "enable" || (action == "status" && n.gnomeSetup.explain)
			n.gnomeSetup = nativeGnomeSetup{
				state: state, explain: explain && !n.showSettings && n.gnomeAvailable() &&
					state != "unavailable" && state != "disabled" && state != "enabled",
			}
			n.syncNativeView()
			window.Invalidate()
		})
	}()
}

func (n *nativeMain) gnomeHint(state string) string {
	switch state {
	case "install", "disabled":
		return n.text("wayland_gnome_off")
	case "enabled":
		if n.clipboardMonitoring {
			return n.text("wayland_gnome_capture")
		}
		return n.text("wayland_gnome_connecting")
	case "update":
		return n.text("wayland_gnome_changed")
	case "pending_login":
		return n.text("wayland_gnome_pending")
	case "globally_disabled":
		return n.text("wayland_gnome_blocked")
	case "unsupported":
		return n.text("wayland_gnome_unsupported")
	case "conflict":
		return n.text("wayland_gnome_conflict")
	default:
		return n.text("wayland_gnome_failed")
	}
}

func (n *nativeMain) gnomeLabel(state string) string {
	switch state {
	case "install":
		return n.text("wayland_gnome_enable")
	case "update":
		return n.text("wayland_gnome_update")
	case "disabled":
		return n.text("wayland_gnome_allow")
	case "pending_login":
		return n.text("wayland_gnome_cancel")
	case "enabled":
		return n.text("wayland_gnome_disable")
	default:
		return n.text("common_retry")
	}
}

func (n *nativeMain) gnomeAction(shortcut bool) {
	if n.gnomeSetup.busy || !n.gnomeAvailable() {
		return
	}
	switch n.gnomeSetup.state {
	case "install", "disabled", "update":
		n.gnomeSetup.confirming = true
		return
	case "enabled", "pending_login":
		if !shortcut {
			n.runGnomeSetup("disable")
			return
		}
	}
	n.gnomeSetup.explain = shortcut
	n.refreshGnomeSetup()
}

func (n *nativeMain) gnomeSettings(c *ui.Context) {
	value := nativeSettingsValue(n, func() nativeGnomeSetup {
		if !n.gnomeAvailable() {
			return nativeGnomeSetup{}
		}
		return n.gnomeSetup
	})
	ui.DynamicOn(value.Get, func(setup nativeGnomeSetup) {
		if setup.state == "" || setup.state == "unavailable" {
			return
		}
		n.settingsForm().Row(c, patterns.FormRowOptions{Stacked: true}).Key("gnome-clipboard").
			Style(s.ColumnSpan(-1), s.Gap(6)).Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Gap(8), s.Align(s.Center)).Children(func() {
				n.settingsForm().Label(c, n.text("wayland_gnome_title")).Style(s.Grow(1))
				n.mainInputs().Button(c, controls.CommandOptions{Label: n.gnomeLabel(setup.state), Disabled: setup.busy}).
					OnClick(n.viewAction(func() { n.gnomeAction(false) }))
			})
			ui.Text(n.gnomeHint(setup.state)).Role(ui.RoleStatus).Style(s.Wrap(true), s.TextColor(s.Palette.TextMuted))
		})
	})
}
