package main

import (
	"context"
	"time"

	"github.com/egoist/mygo/plugins/permissionflow"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/patterns"
)

// Called only by a user command. Passive probes never start a permission flow.
func openAccessibilitySettings() {
	_, _ = permissionflow.Request(context.Background(), permissionflow.Accessibility)
	_ = permissionflow.OpenSettings(permissionflow.Accessibility)
}

func (n *nativeMain) macPermissionRow(c *ui.Context, screen bool) {
	label, hint := n.text("mac_accessibility")+" · ⌘V", n.text("mac_paste_hint")
	open := openAccessibilitySettings
	if screen {
		label, hint = n.text("mac_screen_recording"), n.text("mac_screen_recording_hint")
		open = func() {
			_, _ = permissionflow.Request(context.Background(), permissionflow.ScreenRecording)
			_ = permissionflow.OpenSettings(permissionflow.ScreenRecording)
		}
	}
	type probe struct{ pending, granted, failed bool }
	state := ui.NewSignal(probe{})
	window := n.window
	retired := false
	refresh := func() {
		if retired || state.Peek().pending || n.session == nil || window == nil || n.library == nil {
			return
		}
		session := n.session
		state.Set(probe{pending: true})
		go func() {
			var granted bool
			var err error
			if screen {
				var status permissionflow.Status
				status, err = permissionflow.Check(permissionflow.ScreenRecording)
				granted = status == permissionflow.Granted
			} else {
				// The helper sends the keystroke. Ask that process rather
				// than treating a permission on the UI as sufficient.
				ctx, cancel := context.WithTimeout(session, 3*time.Second)
				granted, err = n.canAutoPaste(ctx)
				cancel()
			}
			window.Update(func() {
				if !retired && n.window == window && !window.IsDestroyed() {
					state.Set(probe{granted: granted && n.session == session, failed: err != nil || n.session != session})
				}
			})
		}()
	}
	if window != nil {
		off := window.OnFocus(refresh)
		ui.OnCleanup(func() { retired = true; off() })
		c.Post(refresh)
	}
	form := n.settingsForm()
	form.Row(c, patterns.FormRowOptions{Detail: true}).Style(s.ColumnSpan(-1)).Children(func() {
		form.InlineLabel(c, label, n.settingsHelpLabel(label), hint)
		ui.DynamicOn(state.Get, func(current probe) {
			status := n.text("mac_access_needed")
			switch {
			case current.pending:
				status = n.text("common_loading")
			case current.failed:
				status = n.text("platform_capabilities_unavailable")
			case current.granted:
				status = n.text("mac_access_granted")
			}
			form.StatusActions(status, current.granted, func() {
				if !current.granted && !current.pending {
					form.CompactAction(c, n.text("mac_open_settings"), false).OnClick(open)
				}
				form.CompactAction(c, n.text("common_retry"), current.pending || window == nil).OnClick(refresh)
			})
		})
	})
}
