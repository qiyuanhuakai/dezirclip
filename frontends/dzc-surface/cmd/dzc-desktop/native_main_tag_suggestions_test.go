package main

import (
	"context"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/uikit"
)

func TestNativeSearchTagPopupSelectsUsingKeyboard(t *testing.T) {
	session, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	n := nativeMain{
		session: session, query: "tag:wor",
		preferences: map[string]string{"app.language": "en"},
	}
	seedTagCatalog(t, &n.tagCatalog, map[string]uint64{"other": 1, "Work Notes": 1, "Workspace": 1})
	setHistoryState(&n.history, protocol.RuntimeState{ServiceInstanceId: "fixture"})
	tester := ui.NewTester(func() {
		c, kit := ui.Current(), uikit.Kit{Mode: "light"}
		header := uikit.HeaderOptions{Title: "DezirClip"}
		n.bindClipboardSearch(c, kit, &header)
		header.Placeholder = "Search clipboard"
		kit.Header(c, header)
	}, 260, 310)
	if err := tester.Click("Search clipboard"); err != nil {
		t.Fatal(err)
	}
	if !tester.HasText("Work Notes") || tester.HasText("other") {
		t.Fatal("opening the search field did not show the filtered tag choices")
	}
	tester.Key(0, ui.KeyDown)
	tester.Key(0, ui.KeyEnter)
	if n.query != "tag:Work Notes" || n.tagSuggestions.presentation().open.Peek() {
		t.Fatalf("query = %q, popup open = %t", n.query, n.tagSuggestions.presentation().open.Peek())
	}
}
