package main

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/controls"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/uikit"
)

func symbolChoices(first rune, count int) []uikit.CharacterChoice {
	options := make([]uikit.CharacterChoice, count)
	for index := range options {
		options[index].Value = string(first + rune(index))
	}
	return options
}

func (g *gallery) characterPanelFixture(c *ui.Context, kit uikit.Kit) {
	windowSize := c.Size()
	width := func() float32 { return windowSize.Get().Width }
	groups := []uikit.CharacterGroup{
		{Label: "Arrows", Choices: symbolChoices(0x2190, 112)},
		{Label: "Technical symbols", Choices: symbolChoices(0x2300, 104)},
		{Label: "Geometric shapes", Choices: symbolChoices(0x25a0, 80)},
		{Label: "Mathematics", Choices: []uikit.CharacterChoice{
			{Value: "∑"}, {Value: "∞"}, {Value: "√"}, {Value: "∫"}, {Value: "≈"}, {Value: "≠"}, {Value: "≤"}, {Value: "≥"},
		}},
	}
	ui.Column().Style(s.Width(s.Fill), s.Height(300)).Children(func() {
		kit.CharacterPanel(c, width, func(contentWidth func() float32) {
			kit.CharacterTabs(c, []uikit.CharacterTab{
				{ID: "emoji", Label: "Emoji"}, {ID: "symbols", Label: "Symbols"}, {ID: "favorites", Label: "Favorites"},
			}, ui.NewSignal("symbols"), nil, func(string) {})
			g.toolbar.PanelSearch(g.query, controls.SearchFieldOptions{Label: "Search symbols", Placeholder: "Search symbols"})
			kit.CharacterList(c, &g.characterList, contentWidth, func() []uikit.CharacterGroup { return groups },
				"Symbols", "No results", nil, nil)
		})
	})
}
