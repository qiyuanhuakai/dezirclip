package main

import (
	"context"
	"encoding/json"
	"fmt"
	"image/color"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-presets/recipes"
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
		c := ui.Current()
		search := n.bindClipboardSearch(c)
		search.Label, search.Placeholder = "Search clipboard", "Search clipboard"
		n.drawClipboardSearch(c, n.mainToolbar(), search)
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

func TestNativePendingSearchFocusRevealsTheHiddenFieldAfterMount(t *testing.T) {
	n := nativeMain{
		focusSearch: true,
		preferences: map[string]string{
			"app.language":        "en",
			"app.show_search_box": "false",
		},
	}
	view := ui.NewTester(func() {
		c := ui.Current()

		search := n.bindClipboardSearch(c)
		ui.Show(n.clipboardSearch().visible.Get, func() { n.drawClipboardSearch(c, n.mainToolbar(), search) })
	}, 380, 160)
	view.Frame()
	if !n.temporarySearch || n.focusSearch || !view.Focused(n.text("search_placeholder", "Search clipboard…")) {
		t.Fatalf("pending focus did not open and focus the field: temporary=%t visible=%t focus=%t labels=%v",
			n.temporarySearch, n.clipboardSearch().visible.Peek(), n.clipboardSearch().focus.Peek(), view.Texts())
	}
}

func portableSearchTestCatalog(t *testing.T) string {
	t.Helper()
	raw, err := recipes.Read("macos")
	if err != nil {
		t.Fatal(err)
	}
	var document map[string]any
	if err := json.Unmarshal(raw, &document); err != nil {
		t.Fatal(err)
	}
	for _, mode := range document["modes"].(map[string]any) {
		data := mode.(map[string]any)
		colors, paint := data["colors"].(map[string]any), data["recipes"].(map[string]any)
		colors["actionTestFill"] = "#13a459"
		paint["button"].(map[string]any)["default"].(map[string]any)["fill"] = "actionTestFill"
		colors["searchTestFill"] = "#a055dd"
		colors["suggestionsTestFill"] = "#182f47"
		colors["suggestionTestSelection"] = "#23ad80"
		paint["field"].(map[string]any)["default"].(map[string]any)["fill"] = "searchTestFill"
		paint["menu"] = map[string]any{"default": map[string]any{"fill": "suggestionsTestFill", "opaqueFill": "suggestionsTestFill", "backdropBlur": 0}}
		paint["menuItem"] = map[string]any{"selected": map[string]any{"fill": "suggestionTestSelection"}}
	}
	compiledSource, err := json.Marshal(document)
	if err != nil {
		t.Fatal(err)
	}
	source := json.RawMessage(compiledSource)
	entry := protocol.DesktopThemePackage{
		Format: "dezirclip-theme", Version: 2, Id: "search-test", Name: "Search test", Base: "mica", Recipe: &source,
	}
	catalog, err := json.Marshal([]protocol.DesktopThemePackage{entry})
	if err != nil {
		t.Fatal(err)
	}
	return string(catalog)
}

func TestNativeSearchUsesPortablePaintAndKeepsTheBoundFilters(t *testing.T) {
	catalog := portableSearchTestCatalog(t)
	for _, mode := range []string{"light", "dark"} {
		t.Run(mode, func(t *testing.T) {
			n := nativeMain{mode: mode, preferences: map[string]string{"app.language": "en"}}
			n.configureThemes("custom:search-test", "", catalog)
			n.theme = "custom:search-test"
			if n.importedTheme == nil || n.importedTheme.recipe == nil {
				t.Fatal("portable test theme did not compile")
			}
			var caption string
			view := ui.NewTester(func() {
				c := ui.Current()
				n.applyWindowTheme(c, n.preset().Tokens())
				search := n.bindClipboardSearch(c)
				caption = search.Label
				n.drawClipboardSearch(c, n.mainToolbar(), search)
			}, 420, 170)
			field, ok := view.AccessByRole(ui.RoleTextField, caption)
			if !ok {
				t.Fatalf("portable search field is missing: %q", caption)
			}
			point := field.Bounds
			if pixel := view.Image().RGBAAt(int(point.X+point.W-8), int(point.Center().Y)); pixel != (color.RGBA{0xa0, 0x55, 0xdd, 0xff}) {
				t.Fatalf("search field did not use its portable recipe fill: %v", pixel)
			}
			if err := view.Click(n.text("type_text")); err != nil {
				t.Fatal(err)
			}
			if n.kind != "text" {
				t.Fatalf("filter did not reach the search controller: %q", n.kind)
			}
			if err := view.Click(n.text("type_text")); err != nil {
				t.Fatal(err)
			}
			if n.kind != "" {
				t.Fatalf("selected filter did not clear: %q", n.kind)
			}
		})
	}
}

func TestPortableTagSuggestionsUseMenuPaintAndKeepTheSearchEditor(t *testing.T) {
	session, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	n := nativeMain{session: session, mode: "light", query: "tag:work", preferences: map[string]string{"app.language": "en"}}
	n.configureThemes("custom:search-test", "", portableSearchTestCatalog(t))
	n.theme = "custom:search-test"
	if n.importedTheme == nil || n.importedTheme.recipe == nil {
		t.Fatal("portable test theme did not compile")
	}
	names := map[string]uint64{"Personal": 1}
	for index := range 12 {
		names[fmt.Sprintf("Work %02d", index)] = 1
	}
	seedTagCatalog(t, &n.tagCatalog, names)
	setHistoryState(&n.history, protocol.RuntimeState{ServiceInstanceId: "fixture"})
	var caption string
	tester := ui.NewTester(func() {
		c := ui.Current()
		n.applyWindowTheme(c, n.preset().Tokens())
		options := n.bindClipboardSearch(c)
		caption = options.Label
		n.drawClipboardSearch(c, n.mainToolbar(), options)
	}, 420, 340)
	if err := tester.Click(caption); err != nil {
		t.Fatal(err)
	}
	field, hasField := tester.AccessByRole(ui.RoleTextField, caption)
	list, hasList := tester.AccessByRole(ui.RoleList, n.text("tags"))
	leftInset := list.Bounds.X - field.Bounds.X
	rightInset := field.Bounds.X + field.Bounds.W - list.Bounds.X - list.Bounds.W
	if !hasField || !hasList || leftInset < 0 || leftInset > 14 || rightInset < 0 || rightInset > 14 ||
		list.Bounds.Y < field.Bounds.Y+field.Bounds.H || list.Bounds.Y+list.Bounds.H > 340 {
		t.Fatalf("suggestions escaped the search field or viewport: field=%+v list=%+v", field.Bounds, list.Bounds)
	}
	menuPoint := list.Bounds
	if got := tester.Image().RGBAAt(int(menuPoint.X-3), int(menuPoint.Y+menuPoint.H/2)); got != (color.RGBA{0x18, 0x2f, 0x47, 0xff}) {
		t.Fatalf("portable suggestions ignored the menu surface: %v", got)
	}
	if tester.HasText("Personal") || tester.HasText("Work 11") {
		t.Fatal("the initial viewport included a filtered-out or unloaded suggestion")
	}
	tester.Key(0, ui.KeyDown)
	tester.Key(0, ui.KeyEnd)
	tester.Frame()
	active, found := tester.AccessByRole(ui.RoleButton, "Work 11")
	if !found || n.tagSuggestions.presentation().active.Peek() != "Work 11" || !tester.Focused(caption) {
		t.Fatal("End did not scroll to the last matching tag while keeping focus in search")
	}
	point := active.Bounds
	if got := tester.Image().RGBAAt(int(point.X+point.W-12), int(point.Y+point.H/2)); got != (color.RGBA{0x23, 0xad, 0x80, 0xff}) {
		t.Fatalf("the active option ignored its selected menuItem role: %v", got)
	}
	tester.Key(0, ui.KeyEnter)
	if n.query != "tag:Work 11" || n.tagSuggestions.presentation().open.Peek() || !tester.Focused(caption) {
		t.Fatalf("tag choice did not update the focused query: %q", n.query)
	}
}

func TestPortableFormAndNumberUseRecipeInsteadOfBaseCSS(t *testing.T) {
	for _, mode := range []string{"light", "dark"} {
		n := nativeMain{mode: mode, preferences: map[string]string{"app.language": "en"}}
		n.configureThemes("custom:search-test", "", portableSearchTestCatalog(t))
		n.theme = "custom:search-test"
		view := ui.NewTester(func() {
			c := ui.Current()
			n.applyWindowTheme(c, n.preset().Tokens())
			ui.Column().Children(func() {
				n.settingsForm().Action(c, "Sample", nil, false)
				n.mainInputs().NumberField(c, ui.NewSignal("30"), "Amount")
			})
		}, 320, 180)
		b, ok := view.Find("Sample")
		if !ok {
			t.Fatal("button not mounted")
		}
		if got := view.Image().RGBAAt(int(b.X+6), int(b.Center().Y)); got != (color.RGBA{0x13, 0xa4, 0x59, 0xff}) {
			t.Fatalf("%s form fill: %v", mode, got)
		}
		field, ok := view.AccessByRole(ui.RoleTextField, "Amount")
		if !ok {
			t.Fatal("field not mounted")
		}
		b = field.Bounds
		if got := view.Image().RGBAAt(int(b.X+b.W-8), int(b.Center().Y)); got != (color.RGBA{0xa0, 0x55, 0xdd, 0xff}) {
			t.Fatalf("%s input fill: %v", mode, got)
		}
	}
}

func TestSearchResumeWaitsForCurrentWindowAndOnlyFocusesOnce(t *testing.T) {
	n := nativeMain{session: context.Background(), resume: 7, showSettings: true, mode: "light",
		preferences: map[string]string{"app.show_search_box": "false"}}
	bindings := n.clipboardSearch()
	n.prepareSearchResume()
	if !bindings.visible.Peek() || bindings.focus.Peek() {
		t.Fatal("search was not prepared independently of input focus")
	}
	n.finishSearchResume(6)
	if bindings.focus.Peek() {
		t.Fatal("late reply from an earlier show moved the cursor")
	}
	var label string
	view := ui.NewTester(func() {
		c := ui.Current()
		search := n.bindClipboardSearch(c)
		label = search.Label
		n.drawClipboardSearch(c, n.mainToolbar(), search)
	}, 420, 180)
	n.resume = 0
	n.finishSearchResume(7)
	view.Image()
	if !view.Focused(label) {
		t.Fatal("newly mounted search input did not get focus")
	}
	n.finishSearchResume(7)
	if bindings.focus.Peek() {
		t.Fatal("search focus was delivered more than once")
	}
	n.resume = 8
	n.prepareSearchResume()
	n.showSettings = true
	n.finishSearchResume(8)
	if bindings.focus.Peek() || n.searchOnResume != 0 {
		t.Fatal("search request survived a change of destination")
	}
}
