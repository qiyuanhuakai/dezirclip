package main

import (
	"context"
	"slices"
	"testing"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/taglibrary"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/controls"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/patterns"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/theme"
	nativerecipes "github.com/qiyuanhuakai/deziro-ui/packages/ui-presets/recipes/native"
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
	active := picker.presentation().active
	if !slices.Equal(picker.matches, []string{"work", "Work Notes", "Workspace"}) || active.Peek() != "" {
		t.Fatalf("search matched %v and highlighted %q", picker.matches, active.Peek())
	}
	if !picker.move(ui.KeyDown) || !picker.move(ui.KeyDown) || active.Peek() != "Work Notes" {
		t.Fatal("Arrow Down did not select the second matching tag")
	}
	seedTagCatalog(t, &catalog, map[string]uint64{"Work Notes": 1, "Workspace": 1})
	picker.refresh("  TAG: work ", &catalog)
	if active.Peek() != "Work Notes" {
		t.Fatal("refresh changed the highlighted tag")
	}
	picker.refresh("tag:space", &catalog)
	if active.Peek() != "" || !slices.Equal(picker.matches, []string{"Workspace"}) {
		t.Fatal("a different query kept the former highlight")
	}
	picker.retire()
	if len(picker.presentation().names.Peek()) != 0 || picker.presentation().open.Peek() {
		t.Fatal("retiring a presentation retained its tag data")
	}
}

func TestRetainedSearchShowsTagPopupWithoutRemountingHeader(t *testing.T) {
	var catalog taglibrary.Catalog
	seedTagCatalog(t, &catalog, map[string]uint64{"other": 1, "Work Notes": 1, "Workspace": 1})
	var picker nativeTagSuggestions
	query := ui.NewSignal("tag:wor")
	show, focus := ui.NewSignal(false), ui.NewSignal(false)
	headerMounted, edits := 0, 0
	chosen := ""
	selectTag := func(name string) string {
		chosen = name
		picker.dismiss()
		return "tag:" + name
	}
	tester := ui.NewTester(func() {
		headerMounted++
		window := &nativeMain{}
		c := ui.Current()
		toolbar := window.mainToolbar()
		toolbar.Header(c, func() patterns.ToolbarOptions {
			return patterns.ToolbarOptions{
				Title: "Clipboard", Actions: []patterns.ToolbarAction{{Icon: controls.Glyph("X"), Label: "Hide"}},
			}
		}, func() {
			ui.Show(show.Get, func() {
				toolbar.Search(c, query, controls.SearchFieldOptions{
					Label: "Search clipboard", Placeholder: "Search clipboard", Focus: focus,
					OnEdit: func(composing bool) {
						edits++
						picker.composing = composing
						if !composing {
							picker.refresh(query.Peek(), &catalog)
						}
					},
					OnFocus: func(focused bool) {
						if focused {
							picker.setVisible(true)
						}
					},
					OnKey: func(key ui.TextKey) bool { return picker.key(key, &catalog, selectTag) },
					Popup: func(input ui.Element) {
						picker.mount(c, input, controls.SearchSuggestionsOptions{Label: "Tags"}, func(c *ui.Context, anchor ui.Element, open *ui.Signal[bool], options controls.SearchSuggestionsOptions) {
							controls.StyledTagSuggestions(c, anchor, open, options, controls.TagSuggestionsStyle{Appearance: func() theme.TagSuggestionsAppearance { return nativerecipes.TagSuggestions("mica", "light") }})
						})
					},
				}, nil, nil)
			})
		})
		ui.Button("Outside").Style(style.Width(130))
		ui.Shortcut(ui.Ctrl, ui.KeyF, func() { show.Set(true); focus.Set(true) })
	}, 280, 320)
	hide, found := tester.Find("Hide")
	if !found || tester.HasText("Search clipboard") {
		t.Fatal("the initially hidden search changed the header")
	}
	tester.Key(ui.Ctrl, ui.KeyF)
	tester.Frame()
	if !tester.HasText("Work Notes") || tester.HasText("other") {
		t.Fatal("focusing search did not show only the matching tags")
	}
	tester.Key(0, ui.KeyDown)
	tester.Key(0, ui.KeyEnter)
	if chosen != "Work Notes" || query.Peek() != "tag:Work Notes" || picker.presentation().open.Peek() {
		t.Fatalf("tag choice %q, query %q, popup open %t", chosen, query.Peek(), picker.presentation().open.Peek())
	}
	if bounds, found := tester.Find("Hide"); !found || bounds != hide || headerMounted != 1 || edits < 2 {
		t.Fatal("editing the search remounted or moved the toolbar")
	}
	if err := tester.Click("Outside"); err != nil {
		t.Fatal(err)
	}
	if err := tester.Click("Search clipboard"); err != nil {
		t.Fatal(err)
	}
	if !picker.presentation().open.Peek() {
		t.Fatal("returning focus did not reopen the suggestions")
	}
	tester.Key(0, ui.KeyEscape)
	if picker.presentation().open.Peek() || query.Peek() != "tag:Work Notes" {
		t.Fatal("Escape did not dismiss the popup while keeping the query")
	}
}
