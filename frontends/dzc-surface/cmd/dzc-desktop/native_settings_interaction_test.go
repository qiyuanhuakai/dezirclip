package main

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/internal/windowappearance"
)

func clickWithoutVerticalShift(t *testing.T, v *ui.Tester, label string) {
	t.Helper()
	anchor, ok := v.Find(label)
	if !ok {
		t.Fatalf("missing control %q", label)
	}
	v.ClickAt(anchor.Center())
	for i := 0; i < 20; i++ {
		v.Frame()
		after, found := v.Find(label)
		if !found || after.Y-anchor.Y > 1 || after.Y-anchor.Y < -1 {
			t.Fatalf("%q moved on frame %d: %+v -> %+v", label, i, anchor, after)
		}
	}
}

func TestSettingsDisclosureHeaderAndNestedHelpStayAnchored(t *testing.T) {
	for _, theme := range []string{"retro", "mica", "acrylic", windowappearance.LiquidGlass, "macos", "scifi", "cove", "folio"} {
		t.Run(theme, func(t *testing.T) {
			n := nativeMain{theme: theme, mode: "light", showSettings: true, preferences: map[string]string{"app.language": "en", "app.theme": theme}, fontChoices: &nativeFontChoices{main: []string{"Example"}}}
			n.configureThemes(theme, "", "")
			v := ui.NewTester(n.windowContent(), 380, 390)
			v.Advance(500 * time.Millisecond)
			scroll := n.settingsStackScroll
			scroll.ScrollTo(0, 92)
			v.Advance(200 * time.Millisecond)
			label := n.text("appearance_settings")
			for _, expanded := range []bool{true, false, true} {
				clickWithoutVerticalShift(t, v, label)
				if n.settingsPaneVisible("appearance") != expanded {
					t.Fatalf("expected expanded=%t", expanded)
				}
			}
			checkSettingsHelpAnchor(t, &n, v, scroll)
		})
	}
	t.Run("split", func(t *testing.T) {
		n := nativeMain{theme: windowappearance.LiquidGlass, mode: "dark", showSettings: true, settingsSection: "appearance", preferences: map[string]string{"app.language": "en"}, fontChoices: &nativeFontChoices{main: []string{"Example"}}}
		v := ui.NewTester(n.windowContent(), 830, 390)
		v.Advance(500 * time.Millisecond)
		checkSettingsHelpAnchor(t, &n, v, n.settingsScroll)
	})
}

func checkSettingsHelpAnchor(t *testing.T, n *nativeMain, v *ui.Tester, scroll *ui.ScrollState) {
	t.Helper()
	label := n.settingsHelpLabel(n.text("font_main", "Interface font"))
	box, ok := v.Find(label)
	if !ok {
		t.Fatal("UI font help is missing")
	}
	scroll.ScrollTo(0, box.Y-151)
	v.Advance(400 * time.Millisecond)
	for _, expanded := range []bool{true, false} {
		clickWithoutVerticalShift(t, v, label)
		if v.HasText(n.text("font_main_hint")) != expanded {
			t.Fatalf("expected help expanded=%t", expanded)
		}
	}
}

func TestPasteAppPickerSavesOnlyChosenIdentifier(t *testing.T) {
	n := nativeMain{theme: windowappearance.LiquidGlass, mode: "light", preferences: map[string]string{"app.language": "en"}}
	list := ui.NewSignal(&pasteAppList{choices: pasteAppOptions([]byte(`[{"id":"editor.exe","name":"editor.exe"},{"id":"org.examples.write","name":"Notepad"},{"id":"bad;id","name":"Invalid"}]`))})
	if len(list.Peek().choices) != 2 {
		t.Fatalf("choices: %+v", list.Peek().choices)
	}
	var saved []string
	refresh := 0
	v := ui.NewTester(func() {
		n.pasteApplicationSetting(ui.Current(), list, func() { refresh++ }, false, func(id string) { saved = append(saved, id) })
	}, 360, 360)
	click := func(label string) {
		t.Helper()
		if err := v.Click(label); err != nil {
			t.Fatalf("click %q: %v", label, err)
		}
		v.Advance(200 * time.Millisecond)
	}
	click(n.text("paste_app_refresh"))
	if refresh != 1 {
		t.Fatal("refresh did not reach app enumerator")
	}
	click(n.text("paste_app_choose"))
	v.Type("note")
	v.Frame()
	if len(saved) != 0 || v.HasText("editor.exe") {
		t.Fatal("search must only filter choices")
	}
	click("Notepad · org.examples.write")
	if len(saved) != 1 || saved[0] != "org.examples.write" {
		t.Fatalf("selected %v", saved)
	}
	click(n.text("paste_app_manual"))
	click(n.text("paste_app_id"))
	v.Type("other.exe")
	click(n.text("paste_app_save"))
	if len(saved) != 2 || saved[1] != "other.exe" {
		t.Fatalf("manual selection %v", saved)
	}
}

func TestPasteAppPickerHasManualFallbackAndRejectsSeparators(t *testing.T) {
	n := nativeMain{preferences: map[string]string{"app.language": "en"}}
	list := ui.NewSignal(&pasteAppList{})
	var saved string
	view := ui.NewTester(func() {
		n.pasteApplicationSetting(ui.Current(), list, func() {}, false, func(id string) { saved = id })
	}, 310, 215)
	if !view.HasText(n.text("paste_app_empty")) {
		t.Fatal("no explanation for empty app discovery")
	}
	if err := view.Click(n.text("paste_app_id")); err != nil {
		t.Fatal(err)
	}
	view.Type("editor;second=auto")
	view.Key(0, ui.KeyEnter)
	if saved != "" {
		t.Fatal("invalid rule was submitted")
	}
}
