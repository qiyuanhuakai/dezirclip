package shortcutsettings

import (
	"context"
	"errors"
	"testing"

	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/preferences"
)

type registration struct {
	kind, key, value string
	epoch            uint64
}

type recordingPort struct {
	call registration
	err  error
}

func (p *recordingPort) SetMainHotkeys(_ context.Context, value string, epoch uint64) error {
	p.call = registration{"main", "", value, epoch}
	return p.err
}

func (p *recordingPort) SetSearchHotkey(_ context.Context, value string, epoch uint64) error {
	p.call = registration{"search", "", value, epoch}
	return p.err
}

func (p *recordingPort) SetPasteHotkey(_ context.Context, key, value string, epoch uint64) error {
	p.call = registration{"paste", key, value, epoch}
	return p.err
}

func (p *recordingPort) SetPrivacyHotkey(_ context.Context, value string) (string, error) {
	p.call = registration{"privacy", "", value, 0}
	return "Ctrl+Shift+F8", p.err
}

func (p *recordingPort) SetPanelHotkey(_ context.Context, key, value string, epoch uint64) error {
	p.call = registration{"panel", key, value, epoch}
	return p.err
}

func TestRoutesNativeShortcutWithOriginalEpoch(t *testing.T) {
	for _, tc := range []struct {
		key, value, saved string
		expected          registration
	}{
		{MainKey, "Alt+V\nCtrl+V", "Alt+V\nCtrl+V", registration{"main", "", "Alt+V\nCtrl+V", 9}},
		{"app.search_hotkey", "F9", "F9", registration{"search", "", "F9", 9}},
		{"app.sequential_hotkey", "F7", "F7", registration{"paste", "app.sequential_hotkey", "F7", 9}},
		{"app.rich_paste_hotkey", "", "", registration{"paste", "app.rich_paste_hotkey", "", 9}},
		{"app.privacy_session_hotkey", "Shift+Ctrl+F8", "Ctrl+Shift+F8", registration{"privacy", "", "Shift+Ctrl+F8", 0}},
		{"app.screenshot_hotkey", "F10", "F10", registration{"panel", "app.screenshot_hotkey", "F10", 9}},
	} {
		t.Run(tc.key, func(t *testing.T) {
			var controller Controller
			scope := preferences.Scope{Host: "host", Epoch: 9}
			port := &recordingPort{}
			write := controller.Begin(scope, tc.key, tc.value)
			if write == nil {
				t.Fatal("write was refused")
			}
			got, err := write.Save(t.Context(), port)
			if err != nil || got != tc.saved || port.call != tc.expected || !controller.Finish(write, scope) {
				t.Fatalf("wanted saved %q and call %+v, got %q and %+v (%v)", tc.saved, tc.expected, got, port.call, err)
			}
		})
	}
}

func TestRetiredShortcutCannotCompleteNewWrite(t *testing.T) {
	var controller Controller
	before := preferences.Scope{Host: "first", Epoch: 4}
	after := preferences.Scope{Host: "second", Epoch: 4}
	old := controller.Begin(before, MainKey, "F8")
	if old == nil || !controller.Pending() || controller.Begin(before, MainKey, "F9") != nil {
		t.Fatal("expected precisely one pending write")
	}
	controller.Retire()
	current := controller.Begin(after, MainKey, "F9")
	if current == nil || controller.Finish(old, after) || !controller.Pending() {
		t.Fatal("old result affected the replacement write")
	}
	after.Epoch++
	if controller.Finish(current, after) || controller.Pending() {
		t.Fatal("epoch change accepted an old result or retained its lock")
	}
}

func TestCancelledShortcutWriteNeverDispatches(t *testing.T) {
	var controller Controller
	write := controller.Begin(preferences.Scope{Host: "host"}, MainKey, "F8")
	if write == nil {
		t.Fatal("write was refused")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	port := &recordingPort{}
	if _, err := write.Save(ctx, port); !errors.Is(err, context.Canceled) || port.call != (registration{}) {
		t.Fatalf("cancelled write dispatched a registration: %+v (%v)", port.call, err)
	}
}

func TestShortcutRegisterErrorReleasesCurrentWrite(t *testing.T) {
	var controller Controller
	scope := preferences.Scope{Host: "host", Epoch: 9}
	write := controller.Begin(scope, "app.search_hotkey", "F8")
	if write == nil {
		t.Fatal("write was refused")
	}
	occupied := errors.New("shortcut occupied")
	port := &recordingPort{err: occupied}
	if _, err := write.Save(t.Context(), port); !errors.Is(err, occupied) {
		t.Fatalf("wanted the original registration error, got %v", err)
	}
	if !controller.Finish(write, scope) || controller.Pending() {
		t.Fatal("registration error left the settings locked")
	}
}
