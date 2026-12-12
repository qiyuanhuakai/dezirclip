package main

import (
	"testing"

	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/patterns"
)

func TestCharacterFlagPreviews(t *testing.T) {
	flags := flagPreviews()
	for _, group := range searchCharacters("emoji", "") {
		if group.ID != "flags" {
			continue
		}
		if len(flags) != len(group.Entries) {
			t.Fatalf("flag previews: got %d, want %d", len(flags), len(group.Entries))
		}
		for _, entry := range group.Entries {
			preview := flags[entry.Value]
			if preview == nil || preview.Bitmap() == nil {
				t.Fatalf("missing flag artwork for %q", entry.Value)
			}
		}
		return
	}
	t.Fatal("flag catalog is missing")
}

func TestCharacterSymbolPreviewKeepsOriginalText(t *testing.T) {
	for _,group:=range searchCharacters("symbols","") {
		entries:=make([]patterns.CharacterChoice,len(group.Entries))
		for i,entry:=range group.Entries { entries[i]=patterns.CharacterChoice{Value:entry.Value} }
		for _,searching:=range []bool{false,true} {
			results:=previewCharacterChoices(entries,"symbols",searching)
			if len(results)!=len(entries) { t.Fatalf("missing glyphs in %s", group.ID) }
			for i,entry:=range entries {
				if results[i].Value!=entry.Value || results[i].Preview==nil || results[i].Preview.Font=="" {
					t.Fatalf("no offline glyph for %q",entry.Value)
				}
			}
		}
	}
}
