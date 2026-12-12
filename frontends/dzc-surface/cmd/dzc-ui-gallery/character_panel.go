package main

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/controls"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/patterns"
	nativerecipes "github.com/qiyuanhuakai/deziro-ui/packages/ui-presets/recipes/native"
)

func symbolChoices(first rune, count int) []patterns.CharacterChoice {
	options := make([]patterns.CharacterChoice, count)
	for index := range options {
		options[index].Value = string(first + rune(index))
	}
	return options
}

func (g *gallery) characterPanelFixture(c *ui.Context, kit *patterns.Characters) {
	windowSize := c.Size()
	width := func() float32 { return windowSize.Get().Width }
	groups := []patterns.CharacterGroup{
		{Label: "Arrows", Choices: symbolChoices(0x2190, 112)},
		{Label: "Technical symbols", Choices: symbolChoices(0x2300, 104)},
		{Label: "Geometric shapes", Choices: symbolChoices(0x25a0, 80)},
		{Label: "Mathematics", Choices: []patterns.CharacterChoice{
			{Value: "∑"}, {Value: "∞"}, {Value: "√"}, {Value: "∫"}, {Value: "≈"}, {Value: "≠"}, {Value: "≤"}, {Value: "≥"},
		}},
	}
	ui.Column().Style(s.Width(s.Fill), s.Height(300)).Children(func() {
		kit.CharacterPanel(c, width, func(contentWidth func() float32) {
			kit.CharacterTabs(c, []patterns.CharacterTab{
				{ID: "emoji", Label: "Emoji"}, {ID: "symbols", Label: "Symbols"}, {ID: "favorites", Label: "Favorites"},
			}, ui.NewSignal("symbols"), nil, func(string) {})
			g.toolbar.PanelSearch(g.query, controls.SearchFieldOptions{Label: "Search symbols", Placeholder: "Search symbols"})
			kit.CharacterList(c, &g.characterList, contentWidth, func() []patterns.CharacterGroup { return groups },
				"Symbols", "No results", nil, nil)
		})
	})
}

func (g *gallery) characters() *patterns.Characters {
	return patterns.NewCharacters(nativerecipes.Characters(g.theme, g.mode), "", nil)
}
