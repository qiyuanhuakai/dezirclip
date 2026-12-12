package main

import (
	"testing"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/patterns"
)

func TestRetainedCharacterTabWaitsForContentAndKeepsSearchMounted(t *testing.T) {
	display := newCharacterDisplay("", "emoji", "emoji")
	pages := make(map[string]int)
	edits := 0
	frame := ui.NewTester(func() {
		ui.Text("Window header")
		window := &nativeMain{}
		display.draw(ui.Current(), window.mainCharacters(), window.mainToolbar(), characterViewOptions{
			label: "Characters", searchLabel: "Find characters", motion: 160 * time.Millisecond,
			tabs: []patterns.CharacterTab{
				{ID: "emoji", Label: "Emoji"},
				{ID: "symbols", Label: "Symbols"},
				{ID: "favorites", Label: "Favorites"},
			},
			onSelect: func(tab string) {
				display.selected.Set(tab)
				display.status.Set(characterDisplayState{pending: true})
			},
			onEdit: func(bool) { edits++ },
			page: func(tab string, _ func() float32) {
				pages[tab]++
				ui.Text("Page " + tab).Style(style.Padding(5))
			},
		})
	}, 400, 320)
	header, found := frame.Find("Window header")
	search, searchMounted := frame.Find("Find characters")
	if !found || !searchMounted || pages["emoji"] != 1 {
		t.Fatal("the initial character page did not mount")
	}
	if err := frame.Click("Find characters"); err != nil {
		t.Fatal(err)
	}
	frame.Type("愛心")
	if display.query.Peek() != "愛心" || edits < 2 {
		t.Fatal("the character search did not deliver its native text edit")
	}
	previousEdits := edits
	if err := frame.Click("Symbols"); err != nil {
		t.Fatal(err)
	}
	if display.selected.Peek() != "symbols" || display.visible.Peek() != "emoji" || pages["symbols"] != 0 {
		t.Fatal("the pending symbol lookup replaced the existing page")
	}
	display.visible.Set("symbols")
	display.status.Set(characterDisplayState{})
	frame.Advance(40 * time.Millisecond)
	if bounds, found := frame.Find("Window header"); !found || bounds != header || pages["symbols"] != 1 {
		t.Fatal("changing the body moved the header or recreated the search field")
	}
	if bounds, found := frame.Find("Find characters"); !found || bounds != search {
		t.Fatal("changing Emoji to Symbols altered the search geometry")
	}
	if edits != previousEdits || display.query.Peek() != "愛心" {
		t.Fatal("changing the result tab remounted or reset the search field")
	}
	if err := frame.Click("Favorites"); err != nil {
		t.Fatal(err)
	}
	display.visible.Set("favorites")
	frame.Advance(200 * time.Millisecond)
	if _, found := frame.Find("Find characters"); found || pages["favorites"] != 1 {
		t.Fatal("favorites still exposes the character search field")
	}
	if err := frame.Click("Emoji"); err != nil {
		t.Fatal(err)
	}
	if display.selected.Peek() != "emoji" {
		t.Fatal("the Emoji tab did not reactivate after being selected before")
	}
	if _, found := frame.AccessByRole(ui.RoleTabPanel, "Emoji"); !found {
		t.Fatal("the character tab panel did not expose the selected tab's name")
	}
}
