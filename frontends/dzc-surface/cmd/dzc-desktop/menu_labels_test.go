package main

import "testing"

func TestMenuBarFollowsSelectedLanguage(t *testing.T) {
	defer systemLanguage.Store(mainLanguage("system"))
	for _, tt := range []struct {
		language, system string
		want             [5]string
	}{
		{"zh", "en-US", [5]string{"显示／隐藏", "设置…", "快速粘贴", "辅助功能…", "退出 DezirClip"}},
		{"tw", "en-US", [5]string{"顯示／隱藏", "設定…", "快速貼上", "輔助使用…", "結束 DezirClip"}},
		{"en", "zh-CN", [5]string{"Show/Hide", "Settings…", "Quick Paste", "Accessibility…", "Quit DezirClip"}},
		{"system", "zh-Hans-CN", [5]string{"显示／隐藏", "设置…", "快速粘贴", "辅助功能…", "退出 DezirClip"}},
		{"system", "zh-Hant-TW", [5]string{"顯示／隱藏", "設定…", "快速貼上", "輔助使用…", "結束 DezirClip"}},
	} {
		systemLanguage.Store(languageForTag(tt.system))
		if got := mainLanguage(tt.language).menuBarLabels(); got != tt.want {
			t.Fatalf("%s on %s: %v", tt.language, tt.system, got)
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
