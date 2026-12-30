package main

import (
	"errors"
	"testing"
	"time"

	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/winv"
	"golang.org/x/sys/windows"
)

func TestWinVRecoveryTargetsOnlyVerifiedWindows(t *testing.T) {
	if !winVRecoveryTarget(26200, 1, 0xaa64) ||
		winVRecoveryTarget(26200, 1, 0x8664) || winVRecoveryTarget(26200, 3, 0xaa64) ||
		winVRecoveryTarget(26100, 1, 0xaa64) || winVRecoveryTarget(26201, 1, 0xaa64) {
		t.Fatal("unexpected Windows build, edition or architecture")
	}
}

func TestWinVRecoveryWaitsForTheSameResponsiveTaskbar(t *testing.T) {
	var gate winVShellGate
	now := time.Now()
	probes, responds := 0, false
	check := func(bar uintptr, elapsed, want time.Duration) {
		t.Helper()
		got := gate.delay(bar, now.Add(elapsed), func(bar uintptr) bool { return bar == 9 },
			func(uintptr) bool { probes++; return responds })
		if got != want {
			t.Fatalf("bar %d at %v: retry = %v, want %v", bar, elapsed, got, want)
		}
	}
	const ms = time.Millisecond
	check(0, 0, 200*ms)
	check(1, 0, 1600*ms)
	check(1, 1500*ms, 100*ms)
	check(2, 1500*ms, 1600*ms)
	check(2, 3100*ms, 200*ms)
	responds = true
	check(2, 3300*ms, 0)
	check(2, 3400*ms, 0)
	check(0, 3500*ms, 200*ms)
	check(2, 3500*ms, 1600*ms)
	check(9, 3600*ms, 0) // An established shell needs no startup wait.
	if probes != 3 {
		t.Fatalf("unexpected taskbar polling: %d", probes)
	}
}

func TestWinVRecoveryPendingDoesNotClaimSuccessOrReinstallOnOrdinaryReads(t *testing.T) {
	bar, delay := uintptr(1), time.Second
	starts, stops, checks := 0, 0, 0
	values := map[string]string{mainShortcutSetting: winv.Binding, winv.Setting: "true"}
	keys := residentMainShortcuts{
		registered:    map[string]bool{winv.Binding: true},
		read:          func() (map[string]string, error) { return values, nil },
		recoveryShell: func() (uintptr, time.Duration) { checks++; return bar, delay },
		startRecovery: func() (func(), error) {
			starts++
			return func() { stops++ }, nil
		},
	}
	check := func(want bool, pending time.Duration) {
		t.Helper()
		if ok, err := keys.winVStatus(true); err != nil || ok != want || keys.recoveryDelay != pending {
			t.Fatalf("status = %t, %v retry %v", ok, err, keys.recoveryDelay)
		}
	}
	check(false, time.Second)
	delay = 0
	check(true, 0)
	check(true, 0)
	bar, delay = 2, time.Second
	check(false, time.Second)
	if starts != 1 || stops != 1 {
		t.Fatalf("replacement: starts %d stops %d", starts, stops)
	}
	values[winv.Setting] = "false"
	keys.refresh()
	if checks != 4 || keys.recoveryDelay != 0 || starts != 1 {
		t.Fatal("opt-out kept probing or restarted a pending hook")
	}
}

func TestWinVRecoveryFollowsManagedClaim(t *testing.T) {
	var starts, stops int
	blocked, fail := true, false
	values := map[string]string{mainShortcutSetting: "Super+V"}
	keys := residentMainShortcuts{
		registered: make(map[string]bool),
		read:       func() (map[string]string, error) { return values, nil },
		register: func(string) error {
			if blocked {
				return winv.ErrClaim
			}
			return nil
		},
		unregister: func(string) {
			if starts != stops {
				t.Fatal("released the hotkey before stopping recovery")
			}
		},
		startRecovery: func() (func(), error) {
			if fail {
				return nil, errors.New("fixture")
			}
			starts++
			return func() { stops++ }, nil
		},
	}
	values[winv.Setting] = "true"
	keys.refresh()
	blocked = false
	values[winv.Setting] = "false"
	keys.refresh()
	if starts != 0 || !keys.registered[winv.Binding] {
		t.Fatal("a conflict or manual binding installed the hook")
	}
	values[winv.Setting], fail = "true", true
	if on, err := keys.winVStatus(true); !on || !errors.Is(err, winv.ErrClaim) {
		t.Fatalf("hook failure was hidden: %v %v", on, err)
	}
	fail = false
	for range 3 {
		if on, err := keys.winVStatus(true); !on || err != nil {
			t.Fatalf("valid takeover: %v %v", on, err)
		}
	}
	if starts != 1 || stops != 0 {
		t.Fatal("reinstalled an existing recovery")
	}
	values[winv.Setting] = "false"
	keys.refresh()
	if stops != 1 {
		t.Fatal("opt out left recovery running")
	}
	values[winv.Setting] = "true"
	keys.refresh()
	values[mainShortcutSetting] = ""
	keys.refresh()
	keys.endRecovery()
	if starts != 2 || stops != 2 {
		t.Fatalf("starts=%d stops=%d", starts, stops)
	}
}

func TestWinVRecoveryForwardsOtherModifiersAndNormalDelivery(t *testing.T) {
	modifiers := []uintptr{windows.VK_LWIN, windows.VK_RWIN, windows.VK_CONTROL, windows.VK_MENU, windows.VK_SHIFT}
	for mask := 0; mask < 32; mask++ {
		down := func(key uintptr) bool {
			for index, modifier := range modifiers {
				if key == modifier {
					return mask&(1<<index) != 0
				}
			}
			t.Fatalf("checked unrelated key %d", key)
			return false
		}
		for _, result := range []uintptr{0, 1} {
			var r shortcutHook
			calls, activations := 0, 0
			got := r.handleWinV(0x100, down, func() uintptr { calls++; return result }, func() { activations++ })
			want := result != 0 && mask >= 1 && mask <= 3
			if calls != 1 || got != result || r.winVHeld != want || (activations == 1) != want {
				t.Fatalf("modifiers=%d result=%d calls=%d activations=%d", mask, result, calls, activations)
			}
		}
	}
}

func TestWinVRecoveryReleasesWithoutReplaying(t *testing.T) {
	var r shortcutHook
	down := func(key uintptr) bool { return key == windows.VK_RWIN }
	activations, calls := 0, 0
	deliver := func() { activations++ }
	next := func() uintptr { calls++; return 1 }
	for range 4 {
		r.handleWinV(0x104, down, next, deliver)
	}
	r.handleWinV(0x105, down, next, deliver)
	r.handleWinV(0x100, down, next, deliver)
	if activations != 2 || calls != 2 {
		t.Fatal("repeat delivered more than one wake")
	}
	// Simulate losing key-up across a desktop change, then pressing Ctrl+V.
	r.handleWinV(0x100, func(key uintptr) bool { return key == windows.VK_CONTROL }, next, deliver)
	if calls != 3 || activations != 2 || r.winVHeld {
		t.Fatal("stale hold intercepted Ctrl+V")
	}
	r.handleWinV(0x100, down, func() uintptr { r.cancelled.Store(true); return 1 }, deliver)
	if activations != 2 {
		t.Fatal("late callback after cancellation")
	}
}
