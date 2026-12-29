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
