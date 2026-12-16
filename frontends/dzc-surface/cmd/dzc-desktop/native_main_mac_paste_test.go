package main

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestMacPasteAccessFromHelper(t *testing.T) {
	for _, tc := range []struct {
		name    string
		methods []string
		err     error
		want    macPasteAccess
	}{
		{"missing report", nil, nil, macPasteUnavailable},
		{"wrong platform", []string{"shortcut", "direct"}, nil, macPasteUnavailable},
		{"denied", []string{"cmd"}, nil, macPasteDenied},
		{"accessibility without keystrokes", []string{"cmd", "direct", "special"}, nil, macPasteAccessibilityOnly},
		{"keystrokes without accessibility", []string{"cmd", "shortcut", "keyboard"}, nil, macPasteKeyboardOnly},
		{"both", []string{"cmd", "shortcut", "keyboard", "direct", "special"}, nil, macPasteReady},
		{"stale success with error", []string{"cmd", "shortcut", "direct"}, errors.New("host unavailable"), macPasteUnavailable},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := macPasteState{afterUpdate: true}
			s.observe(tc.methods, tc.err)
			if s.access != tc.want || s.afterUpdate || s.warning != (tc.want != macPasteReady) {
				t.Fatalf("wrong post-update access: %+v", s)
			}
			s.observe([]string{"cmd", "shortcut", "direct"}, nil)
			if s.access != macPasteReady || s.warning {
				t.Fatalf("restoring access left a stale update warning: %+v", s)
			}
			s.observe([]string{"cmd"}, nil)
			if s.warning {
				t.Fatal("a normal permissions refresh raised an update warning")
			}
		})
	}
}

func TestMacPasteAfterResetNeverReportsPreviousGrant(t *testing.T) {
	for _, failed := range []bool{false, true} {
		n := &nativeMain{preferences: map[string]string{"app.language": "en"}}
		n.macPaste = macPasteState{access: macPasteReady, repaired: !failed, repairFailed: failed}
		v := ui.NewTester(func() { n.macPastePermissionRow(ui.Current()) }, 385, 480)
		if v.HasText(n.text("mac_paste_access_ready")) || !v.HasText(n.text("mac_paste_restart")) ||
			!v.HasText(n.text("mac_open_settings")) || v.HasText(n.text("common_retry")) {
			t.Fatalf("trusted a stale grant after resetting access: %v", v.Texts())
		}
	}
}

func TestMacPastePermissionRowLayout(t *testing.T) {
	for _, tc := range []struct {
		lang, theme, mode string
		width             float32
	}{
		{"zh", "liquid-glass", "dark", 460},
		{"tw", "macos", "light", 320},
		{"en", "retro", "light", 370},
	} {
		t.Run(tc.lang+"/"+tc.theme, func(t *testing.T) {
			n := nativeMain{theme: tc.theme, mode: tc.mode, preferences: map[string]string{"app.language": tc.lang}}
			n.macPaste.access = macPasteReady
			v := ui.NewTester(func() {
				ui.Column().Children(func() { n.macPastePermissionRow(ui.Current()) })
			}, tc.width, 550)
			label := n.text("mac_accessibility") + " · ⌘V"
			checkSpacing := func(after string) {
				t.Helper()
				above, found := v.Find(after)
				status, ok := v.Find(n.text("mac_paste_access_ready"))
				if !found || !ok {
					t.Fatalf("permission row is missing content: %v", v.Texts())
				}
				// Allow for the help icon and alignment of wrapped buttons.
				gap := status.Y - (above.Y + above.H)
				t.Logf("permission status gap = %.1f DIP", gap)
				if gap < 0 || gap > 24 {
					t.Fatalf("permission status gap = %g DIP, above = %v, status = %v", gap, above, status)
				}
			}
			checkSpacing(label)
			for _, after := range []string{n.text("mac_paste_hint"), label} {
				if err := v.Click(n.settingsHelpLabel(label)); err != nil {
					t.Fatal(err)
				}
				v.Frame()
				checkSpacing(after)
			}
		})
	}
}

func TestMacPasteRecoveryAvailableEvenWithStaleGrant(t *testing.T) {
	for _, lang := range []string{"en", "zh", "tw"} {
		t.Run(lang, func(t *testing.T) {
			n := &nativeMain{session: t.Context(), preferences: map[string]string{"app.language": lang}, showSettings: true, settingsWide: true, settingsSection: "clipboard"}
			n.macPaste.access = macPasteReady
			n.resetMacPasteAccess = func(ctx context.Context) error {
				t.Error("checking access or cancelling repair must not alter system permissions")
				return nil
			}
			v := ui.NewTester(func() { n.macPastePermissionRow(ui.Current()) }, 370, 550)
			ready := n.text("mac_paste_access_ready")
			if !strings.Contains(strings.Join(v.Texts(), " "), ready) || !v.HasText(n.text("mac_open_settings")) {
				t.Fatalf("repair not available with a stale grant: %v", v.Texts())
			}
			if err := v.Click(n.text("mac_paste_repair")); err != nil || !v.HasText(n.text("mac_paste_repair_confirm")) {
				t.Fatalf("missing repair confirmation: %v %v", err, v.Texts())
			}
			v.Frame()
			if !v.Focused(n.text("common_cancel")) {
				t.Fatal("confirmation must default to Cancel")
			}
			v.Key(0, ui.KeyEscape)
			v.Frame()
			if v.HasText(n.text("mac_paste_repair_confirm")) || n.macPaste.repairing || !v.Focused(n.text("mac_paste_repair")) {
				t.Fatal("Escape did not cancel repair and restore focus")
			}
			statuses := []string{}
			for _, access := range []macPasteAccess{macPasteReady, macPasteUnavailable, macPasteKeyboardOnly, macPasteAccessibilityOnly, macPasteDenied} {
				status := n.macPasteStatus(access)
				if status == "" || slices.Contains(statuses, status) {
					t.Fatalf("ambiguous status for permissions %d: %q", access, status)
				}
				statuses = append(statuses, status)
			}
		})
	}
}
