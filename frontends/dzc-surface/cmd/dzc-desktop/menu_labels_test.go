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
