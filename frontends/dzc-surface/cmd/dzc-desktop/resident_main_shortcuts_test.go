package main

import (
	"context"
	"errors"
	"maps"
	"reflect"
	"testing"
	"testing/synctest"
	"time"

	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/winv"
)

func TestUpgradeRestoresManagedWinVOnly(t *testing.T) {
	for _, test := range []struct {
		name, keys, pref, want string
		disabled, read, fail   bool
	}{
		{"legacy preference", "Ctrl+Alt+V", "true", "Ctrl+Alt+V\nSuper+V", true, true, false},
		{"only managed chord", "", "true", "Super+V", true, true, false},
		{"saved alias", "Windows+V\r\nShift+Super+V", "true", "Windows+V\r\nShift+Super+V", true, false, false},
		{"unowned OS setting", "Alt+C", "false", "Alt+C", true, false, false},
		{"explicit manual key", "Win+V", "false", "Win+V", false, false, false},
		{"external change", "Alt+C", "true", "Alt+C", false, true, false},
		{"unavailable status", "Alt+C", "true", "Alt+C", false, true, true},
	} {
		t.Run(test.name, func(t *testing.T) {
			values := map[string]string{mainShortcutSetting: test.keys, winv.Setting: test.pref}
			read := false
			got, err := restoredMainKeys(values, func() (bool, error) {
				read = true
				if test.fail {
					return false, context.DeadlineExceeded
				}
				return test.disabled, nil
			})
			if (err != nil) != test.fail || got != test.want || read != test.read || values[mainShortcutSetting] != test.keys {
				t.Fatalf("effective keys = %q, read = %t, err = %v, saved = %v", got, read, err, values)
			}
		})
	}
}

func TestWinVStatusRequiresAResidentClaim(t *testing.T) {
	active := false
	saved := "Ctrl+Alt+V"
	keys := residentMainShortcuts{
		registered: make(map[string]bool),
		register: func(key string) error {
			if !active && key == winv.Binding {
				return winv.ErrClaim
			}
			return nil
		},
		read: func() (map[string]string, error) { return map[string]string{mainShortcutSetting: saved}, nil },
	}
	if enabled, err := keys.winVStatus(true); enabled || err != nil {
		t.Fatal("an unowned DisabledHotkeys value should not turn on the switch")
	}
	saved += "\nWindows+V"
	enabled, err := keys.winVStatus(true)
	if !enabled || !errors.Is(err, winv.ErrClaim) {
		t.Fatal("a failed native claim should offer retry")
	}
	var controller winv.Controller
	scope := winv.Scope{ServiceInstanceId: "original"}
	controller.FinishStatus(controller.BeginStatus(scope), scope, enabled, err)
	view := controller.View(scope)
	if !view.Enabled || !view.Known || !view.Failed {
		t.Fatalf("takeover must remain releasable after conflict: %+v", view)
	}
	active = true
	if enabled, err := keys.winVStatus(true); !enabled || err != nil || !keys.registered[winv.Binding] {
		t.Fatal("retry did not acquire the now available binding")
	}
}

func TestMainShortcutIntentDuringFirstPresentation(t *testing.T) {
	if mainShortcutIntent(false) != "show" || mainShortcutIntent(true) != "toggle" {
		t.Fatal("a queued wakeup must not dismiss the first frame")
	}
}

func TestWinVPreferenceSurvivesExplorerResetOnUpgrade(t *testing.T) {
	saved := map[string]string{mainShortcutSetting: "Ctrl+Alt+V\nSuper+V", winv.Setting: "true"}
	systemOwnsKey := true
	keys := residentMainShortcuts{
		registered: make(map[string]bool),
		read:       func() (map[string]string, error) { return maps.Clone(saved), nil },
		register: func(key string) error {
			if key == winv.Binding && systemOwnsKey {
				return winv.ErrClaim
			}
			return nil
		},
		unregister: func(string) {},
	}
	keys.refresh()
	enabled, err := keys.winVStatus(false)
	if !enabled || !errors.Is(err, winv.ErrSystemChanged) {
		t.Fatalf("preference lost or inactive takeover not disclosed: enabled=%v, err=%v", enabled, err)
	}
	var controller winv.Controller
	scope := winv.Scope{ServiceInstanceId: "upgraded"}
	controller.FinishStatus(controller.BeginStatus(scope), scope, enabled, err)
	if state := controller.View(scope); !state.NeedsRepair || !state.Known || !state.Enabled || !state.Failed {
		t.Fatalf("incorrect state after upgrade: %+v", state)
	}
	controller.RequestChange(scope, true, saved[mainShortcutSetting], true, matchesWinV)
	if !controller.View(scope).Confirming || controller.Changing() {
		t.Fatal("repair should await explicit confirmation")
	}
	controller.CancelConfirmation()
	if controller.BeginChange(scope) != nil {
		t.Fatal("cancelled repair was applied")
	}
	systemOwnsKey = false
	if enabled, err := keys.winVStatus(false); !enabled || err != nil || !keys.registered[winv.Binding] {
		t.Fatal("a usable native registration must not need another Explorer restart")
	}
	saved[winv.Setting], saved[mainShortcutSetting] = "false", "Ctrl+Alt+V"
	if enabled, err := keys.winVStatus(false); enabled || err != nil || keys.registered[winv.Binding] {
		t.Fatal("the effective preference survived an explicit disable")
	}
}

func TestWinVResidentRecovery(t *testing.T) {
	for _, scenario := range []string{"settings unavailable", "old owner", "disabled", "cancel queued", "other chord"} {
		t.Run(scenario, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				posted := make(chan func(), 1)
				calls := map[string]int{}
				values := map[string]string{mainShortcutSetting: "Alt+C\nSuper+V"}
				s := residentMainShortcuts{
					registered: make(map[string]bool),
					register: func(key string) error {
						calls[key]++
						if scenario == "other chord" && key == "Alt+C" || scenario != "other chord" && key == winv.Binding && calls[key] == 1 {
							return errors.New("already registered")
						}
						return nil
					},
					unregister: func(key string) { t.Fatalf("lost an active shortcut: %s", key) },
					post:       func(f func()) { posted <- f },
				}
				defer s.cancel()
				reads := 0
				s.read = func() (map[string]string, error) {
					reads++
					if scenario == "settings unavailable" && reads == 1 {
						return nil, context.DeadlineExceeded
					}
					if scenario == "disabled" && reads > 1 {
						return map[string]string{mainShortcutSetting: "Alt+C"}, nil
					}
					return values, nil
				}
				s.refresh()
				if scenario == "other chord" {
					if s.timer != nil || !s.registered[winv.Binding] {
						t.Fatal("an unrelated conflict must not put Win+V in a retry loop")
					}
					return
				}
				for s.timer != nil {
					select {
					case apply := <-posted:
						if scenario == "cancel queued" {
							s.cancel()
						}
						apply()
					case <-time.After(2 * time.Second):
						t.Fatal("resident did not retry without a focus event")
					}
				}
				expected := map[string]bool{"Alt+C": true}
				if scenario != "disabled" && scenario != "cancel queued" {
					expected[winv.Binding] = true
				}
				if !maps.Equal(s.registered, expected) || calls["Alt+C"] != 1 {
					t.Fatalf("registered = %v, calls = %v", s.registered, calls)
				}
			})
		})
	}
}

func TestWinVStatusReadFailurePreservesOtherKeysAndBoundsRetries(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		posted := make(chan func(), 1)
		reads := 0
		keys := residentMainShortcuts{
			registered: map[string]bool{winv.Binding: true},
			register: func(key string) error {
				if key != "Alt+C" {
					t.Fatalf("attempted to replace an active claim: %s", key)
				}
				return nil
			},
			unregister: func(key string) { t.Fatalf("dropped a live binding: %s", key) },
			read: func() (map[string]string, error) {
				reads++
				return map[string]string{winv.Setting: "true", mainShortcutSetting: "Alt+C"}, context.DeadlineExceeded
			},
			post: func(f func()) { posted <- f },
		}
		keys.refresh()
		defer keys.cancel()
		if !keys.registered["Alt+C"] || !keys.registered[winv.Binding] {
			t.Fatal("unavailable Windows state must not block or unregister shortcuts")
		}
		for attempt := 0; keys.timer != nil && attempt < 7; attempt++ {
			(<-posted)()
		}
		if keys.timer != nil || reads != 7 {
			t.Fatalf("unbounded or missing retries: %d", reads)
		}
	})
}

func TestWinVEnableRetriesOnlyUnclaimedKey(t *testing.T) {
	for _, initial := range []error{winv.ErrClaim, context.DeadlineExceeded, errors.New("MainShortcutHostChanged"), errors.New("SaveFailed")} {
		t.Run(initial.Error(), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				var shell DesktopShell
				var requests []residentRequest
				shell.resident.local = func(ctx context.Context, request residentRequest) error {
					requests = append(requests, request)
					if len(requests) == 1 {
						return initial
					}
					return nil
				}
				scope := winv.Scope{ServiceInstanceId: "test", ExpectedEpoch: 3}
				err := shell.setMainHotkeysOwned(t.Context(), "Ctrl+Alt+V\nSuper+V", scope)
				if initial == winv.ErrClaim {
					if err != nil || len(requests) != 2 || !reflect.DeepEqual(requests[0], requests[1]) {
						t.Fatalf("failed to repeat the rejected claim in the original scope: %v, %v", requests, err)
					}
				} else if err == nil || len(requests) != 1 {
					t.Fatalf("ambiguous or final result replayed: %v, %v", requests, err)
				}
			})
		})
	}
}
