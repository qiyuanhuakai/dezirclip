package main

import (
	"context"
	"errors"
	"log"
	"runtime"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/winv"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/controls"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/patterns"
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

func (n *nativeMain) observeWinVStatus(schedule func()) *ui.Signal[winv.View] {
	state := nativeSettingsValue(n, func() winv.View { return n.winV.View(n.winVScope()) })
	// A resumed window gets a context before the Service identity arrives.
	// BeginStatus rejects that empty scope, and the unknown View alone does
	// not change when history.Reset authorizes the new session.
	scope := nativeSettingsValue(n, func() winv.Scope {
		if n.session == nil {
			return winv.Scope{}
		}
		return n.winVScope()
	})
	ui.Effect(func() {
		current := state.Get()
		if scope.Get().ServiceInstanceId != "" && !current.Known && !current.Failed && !current.Loading && !current.Changing {
			schedule()
		}
	})
	return state
}

func (n *nativeMain) winVSettings(c *ui.Context) {
	if runtime.GOOS != "windows" || n.system == nil {
		return
	}
	state := n.observeWinVStatus(func() { c.Post(n.viewAction(n.loadWinVStatus)) })
	disabled := nativeSettingsValue(n, func() bool { return !n.shortcutAvailable() })
	enabled := nativeSettingsValue(n, func() bool {
		if current := n.winV.View(n.winVScope()); current.Known {
			return current.Enabled
		}
		return n.preferences[winv.Setting] == "true"
	})
	request := func(on bool) {
		n.winV.RequestChange(n.winVScope(), on, n.preferences[mainShortcutSetting], n.preferences[winv.Setting] == "true", matchesWinV)
	}
	ui.Column().Key(winv.Setting).Style(s.ColumnSpan(-1), s.Gap(6)).Children(func() {
		label := n.text("use_win_v_shortcut")
		hint := n.text("use_win_v_shortcut_hint")
		if needsWinVRecovery() {
			hint += "\n" + n.text("win_v_recovery_hint")
		}
		n.settingsForm().ToggleField(c, patterns.FormRowOptions{}, enabled, label, n.settingsHelpLabel(label), hint,
			func() bool { return !state.Get().Known || disabled.Get() }).OnChange(n.viewAction(func() {
			request(enabled.Peek())
		}))
		ui.Show(func() bool { return state.Get().Failed }, func() {
			ui.Show(func() bool { return state.Get().Known }, func() {
				if state.Peek().NeedsRepair {
					n.platformHint("win-v-repair", n.text("win_v_needs_repair"))
				} else {
					n.platformHint("win-v-busy", "Win+V · "+n.text("hotkey_unavailable"))
				}
			})
			n.mainInputs().Button(c, controls.CommandOptions{Label: n.text("common_retry")}).
				Style(nativeSettingReveal).Disabled(func() bool { return state.Get().Loading || disabled.Get() }).
				OnClick(n.viewAction(func() {
					if state.Peek().NeedsRepair {
						request(true)
					} else {
						n.loadWinVStatus()
					}
				}))
		})
	})
}

// Only re-read the claim while a replacement shell settles. Never
// repeat a settings write or an Explorer restart, or block the UI thread.
func (c *residentBridge) winVStatus(ctx context.Context, instance string, released bool) (bool, error) {
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	request := residentRequest{Operation: "win-v-status", Instance: instance, Disabled: released}
	for {
		var status residentReply
		if err := c.exchange(ctx, request, 3*time.Second, &status); err != nil {
			return false, err
		}
		if status.WinVRetryAfter <= 0 {
			return status.WinVEnabled, nil
		}
		select {
		case <-ctx.Done():
			return false, ctx.Err()
		case <-time.After(max(100*time.Millisecond, status.WinVRetryAfter)):
		}
	}
}

func (n *nativeMain) loadWinVStatus() {
	if n.session == nil || n.system == nil {
		return
	}
	request := n.winV.BeginStatus(n.winVScope())
	if request == nil {
		return
	}
	session, system, shell, scope := n.session, n.system, n.shell, n.winVScope()
	saved := n.preferences[winv.Setting] == "true"
	go func() {
		ctx, cancel := context.WithTimeout(session, 4*time.Second)
		defer cancel()
		released, err := system.WinVStatus(ctx)
		enabled := released
		if err == nil && (released || saved) && shell != nil {
			var claimed bool
			claimed, err = shell.resident.winVStatus(ctx, scope.ServiceInstanceId, released)
			if err == nil {
				enabled = claimed
			} else if errors.Is(err, winv.ErrClaim) || errors.Is(err, winv.ErrSystemChanged) {
				enabled = true
			}
		}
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
				if err := library.setSettingOwned(ctx, winv.Setting, value, scope); err != nil || !needsWinVRecovery() {
					return err
				}
				// Activate only after persistence. A failed acquisition must
				// use the same rollback as any other failed Win+V claim.
				enabled, err := shell.resident.winVStatus(ctx, scope.ServiceInstanceId, value == "true")
				if err == nil && value == "true" && !enabled {
					return winv.ErrClaim
				}
				return err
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
			// Finishing invalidates the Explorer status even if the saved
			// preferences did not change (rollback or an earlier notification).
			n.syncNativeView()
		})
	}()
}
