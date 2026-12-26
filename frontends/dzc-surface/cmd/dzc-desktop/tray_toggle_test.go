package main

import "testing"

func TestHostReplacementPreservesCancelledAndSupersedingActivation(t *testing.T) {
	for command, want := range map[string]string{
		"": "minimized", "tray-show:2": "show", "settings": "settings", "search": "search",
		quickPasteActivation:    quickPasteActivation,
		togglePrivacyActivation: togglePrivacyActivation,
		screenshotActivation:    screenshotActivation, regionScreenshotActivation: regionScreenshotActivation,
	} {
		if got := recoveredActivation(command); got != want {
			t.Fatalf("recovered %q as %q, want %q", command, got, want)
		}
	}
}

func TestColdMainLaunchUsesOnlyTheRequestedKeyboardDestination(t *testing.T) {
	for _, command := range []string{"search", "settings", "show", "toggle", "tray-show", "tray-show:3", ""} {
		args := mainLaunchArguments("current", command)
		intent, ok := mainLaunchCommand(args)
		want := ""
		if command == "settings" || command == "search" {
			want = command
		}
		if !ok || args[1] != "current" || intent != want {
			t.Fatalf("launch %q as %q via %q", command, intent, args)
		}
	}
	for _, invalid := range [][]string{nil, {"--main-window", ""}, {"--search"}, {"--main-window", "current", "--paste-next"}, {"--main-window", "current", "--search", "--settings"}} {
		if _, ok := mainLaunchCommand(invalid); ok {
			t.Fatalf("unexpected launch: %q", invalid)
		}
	}
}

func TestTrayToggleCancelsDelayedShowAndPreservesNewerIntent(t *testing.T) {
	var state trayToggleState
	first, hide := state.toggle(false)
	if hide || first == 0 {
		t.Fatal("hidden window must request an authenticated show")
	}
	if _, hide = state.toggle(false); !hide {
		t.Fatal("second click must cancel pending show")
	}
	if state.accept(first) {
		t.Fatal("cancelled show was accepted")
	}
	next, hide := state.toggle(false)
	if hide || state.accept(first) || !state.accept(next) || state.accept(next) {
		t.Fatal("show ownership was not one-shot")
	}
	if _, hide = state.toggle(true); !hide {
		t.Fatal("visible unfocused window must hide")
	}
	next, _ = state.toggle(false)
	state.cancel()
	if state.accept(next) {
		t.Fatal("older tray request survived a different activation")
	}
}
