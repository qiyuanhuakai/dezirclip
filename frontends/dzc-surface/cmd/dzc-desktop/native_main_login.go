package main

import (
	"context"
	"github.com/MoeForge/moego/json"
	"runtime"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/dezirclip/clients/go/client"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/controls"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/patterns"
)

type nativeLoginState struct {
	enabled, known, pending, failed bool
	requested                       *bool
}

func (n *nativeMain) loginSettings(c *ui.Context) {
	state := nativeSettingsValue(n, func() nativeLoginState { return n.login })
	available := nativeSettingsValue(n, func() bool { return n.session != nil && n.history.State().ServiceInstanceId != "" })
	busy := nativeSettingsValue(n, func() bool { return n.mutating })
	enabled := nativeSettingsValue(n, func() bool {
		if n.login.requested != nil {
			return *n.login.requested
		}
		return n.login.enabled
	})
	ui.Effect(func() {
		status := state.Get()
		if available.Get() && !status.known && !status.pending && !status.failed {
			c.Post(n.viewAction(func() { n.loadLogin("") }))
		}
	})
	kit := n.mainInputs()
	n.settingsForm().ToggleField(c, patterns.FormRowOptions{}, enabled, n.text("autostart"), "", "", func() bool {
		status := state.Get()
		return !status.known || status.pending || busy.Get()
	}).OnChange(n.viewAction(func() {
		action := "disable-login"
		if enabled.Peek() {
			action = "enable-login"
		}
		n.loadLogin(action)
	}))
	ui.Show(func() bool { return state.Get().failed }, func() {
		ui.Row().Key("login-failure").Style(s.Gap(6), s.Wrap(true), nativeSettingReveal).Children(func() {
			ui.Text(n.text("native_autostart_failed")).Style(s.TextColor(s.Palette.TextMuted), s.Wrap(true))
			kit.Button(c, controls.CommandOptions{Label: n.text("common_retry")}).
				Disabled(func() bool { return state.Get().pending }).
				OnClick(n.viewAction(func() { n.loadLogin("") }))
		})
	})
}

func (n *nativeMain) loadLogin(action string) {
	if n.session == nil || n.history.State().ServiceInstanceId == "" || n.login.pending {
		return
	}
	n.login.pending, n.login.failed = true, false
	if action != "" {
		enabled := action == "enable-login"
		n.login.requested = &enabled
	}
	session := n.session
	go func() {
		ctx, cancel := context.WithTimeout(session, 20*time.Second)
		defer cancel()
		var err, writeErr error
		var status *bool
		if runtime.GOOS == "darwin" {
			if action != "" && ctx.Err() == nil {
				writeErr = mygo.App.SetOpenAtLogin(action == "enable-login")
			}
			value := mygo.App.OpenAtLogin()
			status = &value
		} else {
			if action != "" {
				_, writeErr = client.PackageTool(ctx, action)
			}
			var raw json.RawMessage
			raw, err = client.PackageTool(ctx, "login-status")
			if err == nil {
				err = json.Unmarshal(raw, &status)
			}
		}
		n.updateIfChanged(session, func() bool {
			n.login.requested = nil
			n.login.pending, n.login.failed = false, writeErr != nil || err != nil || status == nil
			n.login.known = err == nil && status != nil
			if n.login.known {
				n.login.enabled = *status
			}
			return n.settingsPaneVisible("general")
		})
	}()
}
