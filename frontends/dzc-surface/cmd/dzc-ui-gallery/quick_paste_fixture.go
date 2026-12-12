package main

import (
	"strconv"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/controls"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/patterns"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-presets"
	nativerecipes "github.com/qiyuanhuakai/deziro-ui/packages/ui-presets/recipes/native"
)

func (g *gallery) quickPasteFixture(c *ui.Context, preset presets.Preset) {
	opacity, _ := strconv.Atoi(g.state)
	if g.fixture == "quick-paste-rings" {
		opacity = 65
	}
	tokens := preset.Tokens()
	picker := patterns.NewPickerSurface(nativerecipes.Picker(g.theme, g.mode), tokens, "", nil)
	palette := *controls.NewKit(tokens, g.mode == "dark").Theme(c)
	palette.SurfaceHover, palette.SurfacePressed = palette.Selection, palette.Selection
	palette.Background = style.Hex("#6c6c6c")
	c.SetTheme(&palette)
	if g.fixture == "quick-paste-rings" {
		g.quickPasteRingFixture(preset.WindowBackground(94))
		return
	}
	picker.Panel(c, preset.WindowBackground(100).Alpha(float32(opacity)/100), 12, 8).Children(func() {
		picker.Query(c, g.query, "Search clipboard…")
		look := picker.Style(c)
		ui.Column().Style(style.Width(style.Percent(100))).Children(func() {
			patterns.PickerRow(patterns.PickerItem{Label: "Release checklist", Detail: "Editor"}, func() bool { return true }, look)
			patterns.PickerRow(patterns.PickerItem{Label: "Design notes", Detail: "Browser"}, func() bool { return false }, look)
			patterns.PickerRow(patterns.PickerItem{Label: "Preview package ready for testing", Detail: "Terminal"}, func() bool { return false }, look)
		})
	})
}

func (g *gallery) quickPasteRingFixture(tint style.Color) {
	dock := g.state
	if dock == "full" {
		dock = ""
	}
	categories := []patterns.RadialItem{
		{Key: "text", Label: "Text", Active: func() bool { return true }},
		{Key: "image", Label: "Image", CompactLabel: "Img"},
		{Key: "file", Label: "File"},
		{Key: "link", Label: "Link"},
		{Key: "code", Label: "Code"},
		{Key: "video", Label: "Video", CompactLabel: "Vid"},
		{Key: "rich", Label: "Rich text", CompactLabel: "Rich"},
	}
	entries := []patterns.RadialItem{
		{Key: "release", Label: "Release notes", Detail: "Editor", Active: func() bool { return true }},
		{Key: "design", Label: "Design notes", Detail: "Browser"},
		{Key: "report", Label: "Report.pdf", Detail: "Explorer"},
		{Key: "test", Label: "Run tests", Detail: "Terminal"},
		{Key: "update", Label: "Update guide", Detail: "Editor"},
		{Key: "colors", Label: "Colors.png", Detail: "Paint"},
	}
	slots := 8
	if dock != "" {
		slots = 5
	}
	patterns.RadialMenu(patterns.RadialMenuOptions{
		Dock: patterns.RadialDock(dock), Fill: tint,
		Inner: patterns.RadialBand{Items: func() []patterns.RadialItem { return categories }, Slots: len(categories)},
		Outer: patterns.RadialBand{Items: func() []patterns.RadialItem { return entries }, Slots: slots},
	})
}
