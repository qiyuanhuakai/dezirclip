package main

import (
	"context"
	"log"
	"runtime"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/winv"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/uikit"
)

func (n *nativeMain) winVScope() winv.Scope {
	state := n.history.State()
	return winv.Scope{ServiceInstanceId: state.ServiceInstanceId, ExpectedEpoch: state.PrivacyEpoch}
}

func (n *nativeMain) canRemoveMainShortcut(binding string) bool {
	if runtime.GOOS != "windows" || binding != winv.Binding {
		return true
	}
	if state := n.winV.View(n.winVScope()); state.Known {
		return !state.Enabled
	}
	return n.preferences[winv.Setting] != "true"
}

func (n *nativeMain) winVSettings(c *ui.Context, kit uikit.Kit) {
	if runtime.GOOS != "windows" || n.system == nil {
		return
	}
	scope := n.winVScope()
	state := n.winV.View(scope)
	if !state.Known && !state.Failed {
		n.loadWinVStatus()
	}
	enabled := state.Enabled
	if !state.Known {
		enabled = n.preferences[winv.Setting] == "true"
	}
	ui.Column(c.Key(winv.Setting)).ColumnSpan(-1).Gap(6).Children(func() {
		label := n.text("use_win_v_shortcut")
		if kit.SettingsToggleField(c, &enabled, label, n.settingsHelpLabel(label), n.text("use_win_v_shortcut_hint"), !state.Known || !n.shortcutAvailable()) {
			n.winV.RequestChange(scope, enabled, n.preferences[mainShortcutSetting], n.preferences[winv.Setting] == "true",
				func(binding string) bool { return mainShortcutName(binding) == winv.Binding })
		}
		if state.Failed {
			retry := kit.Button(c.Key("win-v-status-retry"), uikit.ButtonOptions{Label: n.text("common_retry"),
				Disabled: state.Loading || !n.shortcutAvailable()})
			retry.Transition(nativeSettingReveal)
			if retry.Clicked() {
				n.loadWinVStatus()
			}
		}
	})
}

func (n *nativeMain) loadWinVStatus() {
	if n.session == nil || n.system == nil {
		return
	}
	request := n.winV.BeginStatus(n.winVScope())
	if request == nil {
		return
	}
	session, system := n.session, n.system
	go func() {
		ctx, cancel := context.WithTimeout(session, 4*time.Second)
		defer cancel()
		enabled, err := system.WinVStatus(ctx)
		n.updateIfChanged(session, func() bool {
			return n.finishWinVStatus(request, enabled, err)
		})
	}()
}

func (n *nativeMain) finishWinVStatus(request *winv.StatusRead, enabled bool, err error) bool {
	return n.winV.FinishStatus(request, n.winVScope(), enabled, err) && n.settingsPaneVisible("clipboard")
}

func (n *nativeMain) confirmWinV() {
	if n.system == nil || !n.shortcutAvailable() {
		return
	}
	request := n.winV.BeginChange(n.winVScope())
	if request == nil {
		return
	}
	scope := request.Scope()
	system, shell, library, window := n.system, n.shell, n.library, n.window
	n.mutating, n.notice = true, ""
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 50*time.Second)
		defer cancel()
		err := request.Apply(ctx, system,
			func(ctx context.Context, value string) error {
				return shell.setMainHotkeysOwned(ctx, value, scope)
			},
			func(ctx context.Context, value string) error {
				return library.setSettingOwned(ctx, winv.Setting, value, scope)
			})
		if err != nil {
			system.Close()
			log.Printf("Win+V change failed: %v", err)
		}
		window.Update(func() {
			current := n.winV.FinishChange(request, n.winVScope())
			if window.IsDestroyed() {
				return
			}
			n.mutating = false
			if n.session != nil {
				n.refreshViewSettings()
			}
			if err != nil && current {
				n.notice = n.text("native_setting_save_failed")
			}
		})
	}()
}
