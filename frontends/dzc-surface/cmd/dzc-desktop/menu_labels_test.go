package main

import "testing"

func TestMenuBarFollowsSelectedLanguage(t *testing.T) {
	for _, tt := range []struct{ language, settings, access, quit string }{
		{"zh", "设置…", "辅助功能…", "退出 DezirClip"},
		{"tw", "設定…", "輔助使用…", "結束 DezirClip"},
		{"en", "Settings…", "Accessibility…", "Quit DezirClip"},
		{"zh", "设置…", "辅助功能…", "退出 DezirClip"},
	} {
		got := mainLanguage(tt.language).menuBarLabels()
		if got[1] != tt.settings || got[3] != tt.access || got[4] != tt.quit {
			t.Fatalf("%s: %v", tt.language, got)
		}
	}
}

func TestMacModifierKeycapsRoundTripWithoutChangingTheRegisteredShortcut(t *testing.T) {
	for chord, label := range map[string]string{
		"Shift+Super+V": "⇧+⌘+V", "Ctrl+Alt+V": "⌃+⌥+V", "Super+Space": "⌘+Space",
		"F10": "F10", "": "",
	} {
		if got := shortcutKeycaps(chord, "darwin"); got != label || mainShortcutName(got) != chord {
			t.Errorf("macOS shortcut %q rendered as %q", chord, got)
		}
		for _, platform := range []string{"windows", "linux"} {
			if shortcutKeycaps(chord, platform) != chord {
				t.Fatalf("%s notation changed", platform)
			}
		}
	}
	if mainShortcutName("Option+Command+V") != "Alt+Super+V" {
		t.Fatal("Mac modifier aliases must preserve the stored identity")
	}
}
