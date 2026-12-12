package main

import (
	"strconv"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/patterns"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/uikit"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-presets"
	nativerecipes "github.com/qiyuanhuakai/deziro-ui/packages/ui-presets/recipes/native"
)

func (g *gallery) opacityFixture(c *ui.Context, preset presets.Preset) {
	opacity, _ := strconv.Atoi(g.state)
	kit := preset.Kit().WithSurfaceOpacity(opacity)
	g.form = patterns.NewForm(nativerecipes.Form(g.theme, g.mode), "", func() int { return opacity })
	kit.Apply(c)
	palette := *c.Theme()
	palette.Background = s.Hex("#6c6c6c")
	c.SetTheme(&palette)
	padding := g.fixturePadding()
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(preset.WindowBackground(opacity))).Children(func() {
		kit.WindowContent(c, func() {
			ui.Row().Style(s.Width(s.Fill), s.Padding(padding[0], padding[1:]...), s.Gap(16), s.Align(s.Start)).Children(func() {
				ui.Column().Style(s.Width(246)).Children(func() {
					g.form.Section(c, "Appearance", g.groupOpen, nil, func() {
						g.form.Label(c, "Color theme")
						kit.SearchSelect(c, uikit.SearchSelectOptions{Label: "Color mode", NoMatches: "No matches", Value: g.choice,
							Choices: []uikit.SelectOption{
								{Value: "system", Label: "System"}, {Value: "light", Label: "Light"},
								{Value: "dark", Label: "Dark"}, {Value: "disabled", Label: "Unavailable", Disabled: true},
							},
						})
					})
				})
				ui.Column().Style(s.Grow(1)).Children(func() {
					kit.HistoryCard(c, uikit.HistoryCardOptions{Source: "Editor", Time: "12:30", Summary: "Clipboard entry",
						Actions: []uikit.HeaderAction{{Icon: "pin", Label: "Pin"}, {Icon: "tag", Label: "Tags"}, {Icon: "hide", Label: "Delete"}},
					})
				})
			})
		})
	})
}
