package main

import (
	"runtime"
	"strconv"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
)

func TestNativeCaptureSettingsUseCurrentToolsAndEngineState(t *testing.T) {
	t.Setenv("WAYLAND_DISPLAY", "")
	t.Setenv("WAYLAND_SOCKET", "")
	t.Setenv("XDG_SESSION_TYPE", "x11")
	for _, width := range []int{348, 820} {
		t.Run(strconv.Itoa(width), func(t *testing.T) {
			n := nativeMain{
				showSettings: true, settingsSection: "tools", theme: "liquid-glass", mode: "dark",
				preferences: map[string]string{"app.language": "en"},
				ocrEngine:   &protocol.OcrEngineInfo{EngineName: "Example OCR", Available: true},
			}
			view := ui.NewTester(n.windowContent(), float32(width), 900)
			if width < nativeSplitWidth {
				if err := view.Click(n.text("tools_settings")); err != nil {
					t.Fatal(err)
				}
			}
			full, haveFull := view.Find(n.text("screenshot_full_hotkey"))
			action, haveAction := view.Find(n.text("capture_region_now"))
			status := "Example OCR (" + n.text("ocr_engine_available") + ")"
			if !haveFull || !haveAction || action.Y < full.Y || !view.HasText(n.text("quick_paste_hotkey_label")) || !view.HasText(status) {
				t.Fatalf("capture settings are incomplete or out of order: %v", view.Texts())
			}
			scope := preferenceScope(protocol.RuntimeState{ServiceInstanceId: "host"})
			n.preferenceController.BeginWrite(scope, nativeQuickPasteLayout.Key, "ring")
			n.syncSettingsView()
			view.Frame()
			if !view.HasText(n.text("quick_paste_full_sectors")) || !view.HasText(n.text("quick_paste_half_sectors")) {
				t.Fatal("sector settings did not appear while the selected layout was saving")
			}
			if runtime.GOOS == "linux" {
				t.Setenv("XDG_SESSION_TYPE", "wayland")
				wayland := nativeMain{
					showSettings: true, settingsSection: "tools",
					preferences: map[string]string{"app.language": "en", nativeQuickPasteLayout.Key: "ring"},
				}
				waylandView := ui.NewTester(wayland.windowContent(), float32(width), 900)
				if width < nativeSplitWidth {
					if err := waylandView.Click(wayland.text("tools_settings")); err != nil {
						t.Fatal(err)
					}
				}
				if !waylandView.HasText(n.text("quick_paste_full_sectors")) || waylandView.HasText(n.text("quick_paste_half_sectors")) {
					t.Fatal("Wayland without Layer Shell must show only full ring sectors")
				}
				t.Setenv("XDG_SESSION_TYPE", "x11")
			}
			n.preferenceController.Retire(false)
			screenshot := n.preferenceController.BeginWrite(scope, "app.screenshot_enabled", "false")
			quickPaste := n.preferenceController.BeginWrite(scope, "app.quick_paste_enabled", "false")
			n.syncSettingsView()
			view.Frame()
			if view.HasText(n.text("capture_region_now")) || view.HasText(n.text("quick_paste_hotkey_label")) {
				t.Fatal("panel details did not follow the pending switch values")
			}
			n.preferenceController.FinishWrite(screenshot, scope)
			n.preferenceController.FinishWrite(quickPaste, scope)
			n.applySavedSetting("app.screenshot_enabled", "false")
			n.applySavedSetting("app.quick_paste_enabled", "false")
			n.ocrEngineFailed = true
			n.syncSettingsView()
			view.Frame()
			if view.HasText(n.text("capture_region_now")) || view.HasText(n.text("quick_paste_hotkey_label")) ||
				view.HasText(status) || !view.HasText(n.text("ocr_engine_check_failed")) || !view.HasText(n.text("common_retry")) {
				t.Fatalf("capture settings did not follow current state: %v", view.Texts())
			}
			screenshot = n.preferenceController.BeginWrite(scope, "app.screenshot_enabled", "true")
			quickPaste = n.preferenceController.BeginWrite(scope, "app.quick_paste_enabled", "true")
			n.syncSettingsView()
			view.Frame()
			if view.HasText(n.text("screenshot_full_hotkey")) || view.HasText(n.text("quick_paste_hotkey_label")) {
				t.Fatal("shortcut details appeared before the resident acknowledged enabling the panels")
			}
			n.preferenceController.FinishWrite(screenshot, scope)
			n.preferenceController.FinishWrite(quickPaste, scope)
			n.applySavedSetting("app.screenshot_enabled", "true")
			n.applySavedSetting("app.quick_paste_enabled", "true")
			n.syncSettingsView()
			view.Frame()
			if !view.HasText(n.text("screenshot_full_hotkey")) || !view.HasText(n.text("quick_paste_hotkey_label")) {
				t.Fatal("shortcut details were missing after the resident acknowledged enabling the panels")
			}
		})
	}
}
