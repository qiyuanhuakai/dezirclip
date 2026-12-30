package main

import (
	"context"
	"errors"
	"runtime"
	"slices"
	"strconv"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/winv"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/internal/desktop/application"
)

type winVFixture struct {
	steps   []string
	failAt  string
	failed  error
	changed bool
}

func (f *winVFixture) step(ctx context.Context, operation string) error {
	f.steps = append(f.steps, operation)
	if operation == f.failAt {
		return f.failed
	}
	return ctx.Err()
}

func (f *winVFixture) BeginWinV(ctx context.Context, enabled bool) (protocol.WindowsSettingResult, error) {
	return protocol.WindowsSettingResult{Value: f.changed, Token: "pending"}, f.step(ctx, "begin="+strconv.FormatBool(enabled))
}

func (f *winVFixture) FinishWinV(ctx context.Context, token string, rollback bool) (bool, error) {
	return true, f.step(ctx, token+"/rollback="+strconv.FormatBool(rollback))
}

func (f *winVFixture) RestartExplorer(ctx context.Context) error {
	return f.step(ctx, "restart")
}

func TestWinVSwitchPreservesOtherBindingsAndRollsBack(t *testing.T) {
	failure := errors.New("simulated write failed")
	for _, test := range []struct {
		name, oldKeys, failAt string
		enable, changed       bool
		want                  []string
	}{
		{"enable", "Alt+C\nCtrl+Shift+V", "", true, true, []string{
			"begin=true", "restart", "hotkeys=Alt+C\nCtrl+Shift+V\nSuper+V", "pref=true", "pending/rollback=false",
		}},
		{"disable", "Alt+C\r\nWin+V\r\nWin+Shift+V", "", false, true, []string{
			"begin=false", "hotkeys=Alt+C\nWin+Shift+V", "restart", "pref=false", "pending/rollback=false",
		}},
		{"disable restored legacy claim", "Alt+C", "", false, true, []string{
			"begin=false", "hotkeys=Alt+C", "restart", "pref=false", "pending/rollback=false",
		}},
		{"registration failure restores the system shortcut", "Alt+C", "hotkeys=Alt+C\nSuper+V", true, true, []string{
			"begin=true", "restart", "hotkeys=Alt+C\nSuper+V", "hotkeys=Alt+C", "pending/rollback=true", "restart",
		}},
		{"disable persistence failure restores original binding", "Alt+C\nWin+V", "pref=false", false, true, []string{
			"begin=false", "hotkeys=Alt+C", "restart", "pref=false", "pending/rollback=true", "restart",
			"hotkeys=Alt+C\nWin+V", "pref=true",
		}},
		{"claim saved alias when no restart is needed", "Alt+C\nWindows+V", "", true, false, []string{
			"begin=true", "hotkeys=Alt+C\nWindows+V", "pref=true", "pending/rollback=false",
		}},
		{"failed commit restores keys and preference", "Alt+C", "pending/rollback=false", true, true, []string{
			"begin=true", "restart", "hotkeys=Alt+C\nSuper+V", "pref=true", "pending/rollback=false",
			"hotkeys=Alt+C", "pending/rollback=true", "restart", "pref=false",
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			system := &winVFixture{changed: test.changed, failAt: test.failAt, failed: failure}
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			scope := winv.Scope{ServiceInstanceId: "winv-fixture", ExpectedEpoch: 3}
			var controller winv.Controller
			status := controller.BeginStatus(scope)
			if !controller.FinishStatus(status, scope, !test.enable, nil) {
				t.Fatal("failed to record the original Win+V setting")
			}
			controller.RequestChange(scope, test.enable, test.oldKeys, !test.enable,
				func(binding string) bool { return mainShortcutName(binding) == winv.Binding })
			request := controller.BeginChange(scope)
			if request == nil {
				t.Fatal("no confirmed Win+V change")
			}
			err := request.Apply(ctx, system,
				func(ctx context.Context, value string) error {
					err := system.step(ctx, "hotkeys="+value)
					if err != nil {
						cancel()
					}
					return err
				},
				func(ctx context.Context, value string) error { return system.step(ctx, "pref="+value) })
			if !slices.Equal(system.steps, test.want) {
				t.Fatalf("operations = %q, want %q", system.steps, test.want)
			}
			if test.failAt == "" && err != nil || test.failAt != "" && !errors.Is(err, failure) {
				t.Fatalf("unexpected Win+V result: %v", err)
			}
			if errors.Is(err, context.Canceled) {
				t.Fatal("rollback reused the canceled settings context")
			}
		})
	}
}

func TestWinVStatusFollowsResumedServiceIdentity(t *testing.T) {
	n := nativeMain{showSettings: true, settingsWide: true, settingsSection: "clipboard"}
	n.settingsUI = &nativeSettingsView{section: ui.NewSignal("clipboard"), bindings: make(map[uint64]func())}
	var requests []*winv.StatusRead
	var state *ui.Signal[winv.View]
	view := ui.NewTester(func() {
		state = n.observeWinVStatus(func() {
			if request := n.winV.BeginStatus(n.winVScope()); request != nil {
				requests = append(requests, request)
			}
		})
	}, 360, 240)
	frame := func() {
		n.syncSettingsView()
		view.Frame()
	}
	for i := 0; i < 2; i++ {
		n.session = context.Background()
		frame()
		if len(requests) != i {
			t.Fatal("read before the resumed window had a Service identity")
		}
		n.history.Reset(protocol.RuntimeState{ServiceInstanceId: "service", PrivacyEpoch: 4}, n.historyFilter())
		frame()
		frame()
		if len(requests) != i+1 || !state.Peek().Loading {
			t.Fatalf("resume %d left the switch without one status read: %+v", i, state.Peek())
		}
		if i == 0 {
			n.session = nil
			n.history.Retire()
			n.winV.RetirePresentation()
			frame()
		}
	}
	if n.finishWinVStatus(requests[0], true, nil) || !n.finishWinVStatus(requests[1], false, nil) {
		t.Fatal("the retired read displaced the current status")
	}
	frame()
	if got := state.Peek(); !got.Known || got.Enabled || got.Loading || len(requests) != 2 {
		t.Fatalf("resumed switch did not reach the confirmed off state: %+v", got)
	}
}

func TestWinVSettingsKeepSwitchOnWhileOfferingRepair(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Windows-only switch")
	}
	n := sampleSkinWindow(t, "liquid-glass", "light", "settings", "")
	n.session = t.Context()
	n.system = application.NewSystemSettings(nil)
	setHistoryInstance(&n.history, "fixture")
	n.preferences[winv.Setting] = "true"
	n.preferences[mainShortcutSetting] = "Alt+C"
	scope := n.winVScope()
	n.winV.FinishStatus(n.winV.BeginStatus(scope), scope, true, winv.ErrSystemChanged)
	view := ui.NewTester(func() {
		c := ui.Current()
		n.applyWindowTheme(c, n.preset().Tokens())
		n.winVSettings(c)
	}, 440, 290)
	toggle, ok := view.AccessByRole(ui.RoleCheckBox, n.text("use_win_v_shortcut"))
	if !ok || !toggle.Checked || toggle.Disabled || !view.HasExactText(n.text("win_v_needs_repair")) {
		t.Fatalf("lost takeover or missing repair explanation: %+v %v", toggle, view.Texts())
	}
	if err := view.Click(n.text("common_retry")); err != nil {
		t.Fatal(err)
	}
	if state := n.winV.View(scope); !state.Confirming || state.Changing {
		t.Fatalf("repair did not wait for user confirmation: %+v", state)
	}
}

func TestWinVStatusBeforeLoadingUpgradedSettingsIsIgnored(t *testing.T) {
	n := nativeMain{}
	n.history.Reset(protocol.RuntimeState{ServiceInstanceId: "fixture"}, n.historyFilter())
	scope := n.winVScope()
	old := n.winV.BeginStatus(scope)
	n.configured(map[string]string{winv.Setting: "true", mainShortcutSetting: "Ctrl+Alt+V\nSuper+V"})
	if old == nil || n.winV.FinishStatus(old, scope, false, nil) || n.winV.View(scope).Known {
		t.Fatal("an early status read masked the upgraded preference")
	}
	fresh := n.winV.BeginStatus(scope)
	if !n.winV.FinishStatus(fresh, scope, true, nil) || !n.winV.View(scope).Enabled {
		t.Fatal("restored preference did not reach the enabled state")
	}
	n.configured(map[string]string{winv.Setting: "true", mainShortcutSetting: "Ctrl+Alt+V\nSuper+V", "app.language": "zh"})
	if !n.winV.View(scope).Known {
		t.Fatal("an unrelated preference should not discard the active registration")
	}
}

func TestWinVStatusRepaintsTheOpenClipboardSettings(t *testing.T) {
	for _, wide := range []bool{false, true} {
		t.Run("wide="+strconv.FormatBool(wide), func(t *testing.T) {
			open := ui.NewSignal(true)
			n := nativeMain{showSettings: true, settingsWide: wide, settingsSection: "clipboard",
				settingsOpen: map[string]*ui.Signal[bool]{"clipboard": open}}
			n.history.Reset(protocol.RuntimeState{ServiceInstanceId: "winv-fixture", PrivacyEpoch: 3}, n.historyFilter())
			scope := n.winVScope()
			for _, key := range []string{mainShortcutSetting, winv.Setting} {
				if !n.preferenceVisible(key) {
					t.Fatalf("%s did not refresh the clipboard shortcut controls", key)
				}
			}
			request := n.winV.BeginStatus(scope)
			if !n.finishWinVStatus(request, true, nil) {
				t.Fatal("Win+V status did not invalidate the visible Clipboard pane")
			}
			if view := n.winV.View(scope); !view.Known || !view.Enabled || view.Loading {
				t.Fatalf("Win+V actual status did not reach the view: %+v", view)
			}

			n.settingsSection = "general"
			open.Set(false)
			n.settingsOpen["general"] = ui.NewSignal(true)
			if n.preferenceVisible(mainShortcutSetting) || n.preferenceVisible(winv.Setting) {
				t.Fatal("the general pane has no global shortcut controls")
			}
			request = n.winV.BeginStatus(scope)
			if n.finishWinVStatus(request, false, nil) {
				t.Fatal("Win+V status invalidated an unrelated pane")
			}
		})
	}
}
