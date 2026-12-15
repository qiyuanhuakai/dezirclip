package main

import (
	"strings"
	"testing"
)

func TestHiddenActionFailureSurvivesUntilTheNextPresentation(t *testing.T) {
	shell := &DesktopShell{}
	shell.reportActionFailure(nil, privacyShortcutFailure)
	n := &nativeMain{shell: shell, preferences: map[string]string{"app.language": "en"}}
	shell.showActionFailure(n)
	if n.notice != n.text("privacy_shortcut_unconfirmed") || !strings.Contains(n.notice, "privacy session") {
		t.Fatal("privacy shortcut failure was lost while the renderer was closed")
	}
	n.notice = "other"
	shell.showActionFailure(n)
	if n.notice != "other" {
		t.Fatal("a stale failure was shown again")
	}
	shell.reportActionFailure(n, pasteShortcutFailure)
	shell.showActionFailure(n)
	if !strings.Contains(n.notice, "before retrying") {
		t.Fatal("unconfirmed paste must not suggest a blind retry")
	}
}

func TestDesktopShortcutAssignment(t *testing.T) {
	n := &nativeMain{preferences: map[string]string{"app.language": "en"}}
	const chord = "Ctrl+Alt+K"
	read := func() string { return n.shortcutAssignment(mainShortcutSetting, chord) }
	if read() != "" {
		t.Fatal("an ordinary desktop should not display portal messages")
	}
	n.shortcutBindings = map[string]string{chord: "Super+K"}
	if got := read(); !strings.Contains(got, chord) || !strings.Contains(got, "Super+K") {
		t.Fatalf("missing desktop reassignment: %q", got)
	}
	n.shortcutBindings[chord] = "CTRL+ALT+k"
	if got := read(); got != "" {
		t.Fatalf("matching desktop shortcut reported as changed: %q", got)
	}
	n.shortcutBindings = map[string]string{}
	if !strings.Contains(read(), "not confirmed") || n.shortcutAssignment(mainShortcutSetting, "MouseMiddle") != "" {
		t.Fatal("removing a portal assignment must not change the separate middle-click explanation")
	}
	n.shortcutRegistered = func(setting, chord string) bool {
		return setting == mainShortcutSetting && chord == "Ctrl+Alt+K"
	}
	if read() != "" || !strings.Contains(n.shortcutAssignment("app.search_hotkey", "Super+F"), "⌘+F") {
		t.Fatal("macOS conflict should identify the unavailable key for the affected action")
	}
}
