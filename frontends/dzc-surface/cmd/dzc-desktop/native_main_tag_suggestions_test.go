package main

import (
	"context"
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/taglibrary"
)

func seedTagCatalog(t *testing.T, catalog *taglibrary.Catalog, counts map[string]uint64) {
	t.Helper()
	state := protocol.RuntimeState{ServiceInstanceId: "fixture"}
	catalog.Invalidate()
	_, read := catalog.Begin(context.Background(), state)
	if read == nil || !catalog.Complete(read, state, taglibrary.NewSnapshot(counts), nil) {
		t.Fatal("could not seed the tag catalog")
	}
}

func TestTagSuggestionsPreserveSelectionAcrossCatalogRefresh(t *testing.T) {
	var catalog taglibrary.Catalog
	seedTagCatalog(t, &catalog, map[string]uint64{"misc": 1, "work": 1, "Work Notes": 1, "Workspace": 1})
	var picker nativeTagSuggestions
	picker.refresh("  TAG: work ", &catalog)
	if !slices.Equal(picker.matches, []string{"work", "Work Notes", "Workspace"}) || picker.active != -1 {
		t.Fatalf("search matched %v and selected %d", picker.matches, picker.active)
	}
	if !picker.move(ui.KeyDown) || !picker.move(ui.KeyDown) || picker.active != 1 {
		t.Fatal("Arrow Down did not select the second matching tag")
	}
	seedTagCatalog(t, &catalog, map[string]uint64{"Work Notes": 1, "Workspace": 1})
	picker.refresh("  TAG: work ", &catalog)
	if picker.active != 0 || picker.matches[picker.active] != "Work Notes" {
		t.Fatal("refresh changed the highlighted tag")
	}
	picker.refresh("tag:space", &catalog)
	if picker.active != -1 || !slices.Equal(picker.matches, []string{"Workspace"}) {
		t.Fatal("a different query kept the former highlight")
	}
}

func TestNativeSearchTagPopupSelectsUsingKeyboard(t *testing.T) {
	n := nativeMain{
		session:     context.Background(),
		query:       "tag:wor",
		preferences: map[string]string{"app.language": "en"},
	}
	seedTagCatalog(t, &n.tagCatalog, map[string]uint64{"other": 1, "Work Notes": 1, "Workspace": 1})
	setHistoryState(&n.history, protocol.RuntimeState{ServiceInstanceId: "fixture"})
	tester := ui.NewTester(func(c *ui.Context) {
		input := ui.TextInput(c, &n.query).Width(240).Label("Search clipboard").OnTextKey(n.searchKey)
		n.tagSuggestionsView(c, input)
	}, 260, 310)
	if err := tester.Click("Search clipboard"); err != nil {
		t.Fatal(err)
	}
	if !tester.HasText("Work Notes") || tester.HasText("other") {
		t.Fatal("opening the search field did not show the filtered tag choices")
	}
	tester.Key(0, ui.KeyDown)
	tester.Key(0, ui.KeyEnter)
	if n.query != "tag:Work Notes" || n.tagSuggestions.open {
		t.Fatalf("query = %q, popup open = %t", n.query, n.tagSuggestions.open)
	}
}
