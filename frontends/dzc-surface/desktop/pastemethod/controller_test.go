package pastemethod

import "testing"

func TestMigrationAndIndependentRules(t *testing.T) {
	s := Parse("game_mode")
	if s.Strategy() != "text_insert" || s.Method != "keyboard:10" {
		t.Fatal(s)
	}
	s = Parse(s.Rule("editor.exe", false))
	s = Parse(s.WithMethod("ctrl_v"))
	if s.Strategy() != "shortcut" || s.Rules[0] != "editor.exe=keyboard:10" {
		t.Fatal(s)
	}
	if s.Rule("EDITOR.EXE", true) != "ctrl_v" || s.Rule("a;bad", false) != "" {
		t.Fatal(s)
	}
}
