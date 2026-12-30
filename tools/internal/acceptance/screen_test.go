package acceptance

import (
	"strings"
	"testing"
)

func TestTerminalReassemblesSplitPromptAndErasesOldPixels(t *testing.T) {
	var v vtScreen
	data := "old prompt\x1b[2J\x1b[2;5H中🙂 document\x1b[2;10H\x1b[Knew\x1b[6n"
	seen := 0
	for i := range len(data) {
		if v.feed([]byte{data[i]}) {
			seen++
		}
	}
	if s := v.text(); !strings.Contains(s, "中🙂 new") || strings.Contains(s, "old") || strings.Contains(s, "document") || seen != 1 {
		t.Fatal("terminal cell reconstruction", s, seen)
	}
}

func TestErasingScrollbackPreservesTheActiveTerminalPage(t *testing.T) {
	var v vtScreen
	v.feed([]byte("prompt\x1b[?1049h\x1b[HHistory\r\nEnter insert\x1b[3J"))
	if v.text()[:7] != "History" || !strings.Contains(v.text(), "Enter insert") || strings.Contains(v.text(), "prompt") {
		t.Fatal("clearing scrollback changed the active viewport")
	}
}

func TestTerminalImplicitLineWrapAcrossConPTYChunks(t *testing.T) {
	var v vtScreen
	const cols = 110
	row := func(s string) string { return s + strings.Repeat(" ", cols-len(s)) }
	stream := "\x1b[?1049h" + row("") + "\x1b[33m" + row("History") + row("Preview") +
		strings.Repeat(row(""), 26) + row("Enter insert")
	for i := 0; i < len(stream); i += 7 {
		v.feed([]byte(stream[i:min(i+7, len(stream))]))
	}
	rows := strings.Split(v.text(), "\n")
	if rows[1] != row("History") || rows[2] != row("Preview") || rows[29] != row("Enter insert") {
		t.Fatal("full-width rows lost their contents")
	}
	v.feed([]byte("\r\nNext"))
	if !strings.HasPrefix(v.text(), "History") || !strings.Contains(v.text(), "Next") {
		t.Fatal("bottom margin failed to scroll exactly once")
	}
	v.feed([]byte("\x1b[H" + row("") + "\x1b[3;1Hnew"))
	if !strings.HasPrefix(strings.Split(v.text(), "\n")[2], "new") {
		t.Fatal("cursor movement did not cancel pending wrap")
	}
	v.feed([]byte("\x1b[?7l\x1b[H" + row("one") + "x"))
	if v.row != 0 || v.cells[0][cols-1] != 'x' {
		t.Fatal("disabled auto-wrap changed rows")
	}
}
