package main

import (
	"strconv"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/uikit"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-presets"
)

func (g *gallery) quickPasteFixture(c *ui.Context, preset presets.Preset) {
	opacity, _ := strconv.Atoi(g.state)
	if g.fixture == "quick-paste-rings" {
		opacity = 65
	}
	kit := preset.Kit()
	kit.Apply(c)
	palette := *c.Theme()
	palette.Background = style.Hex("#6c6c6c")
	c.SetTheme(&palette)
	if g.fixture == "quick-paste-rings" {
		g.quickPasteRingFixture(kit, preset.WindowBackground(94))
		return
	}
	kit.QuickPastePanel(preset.WindowBackground(100).Alpha(float32(opacity) / 100)).Children(func() {
		kit.QuickPasteSearch(g.query, "Search clipboard…")
		ui.Column().Style(style.Width(style.Percent(100))).Children(func() {
			kit.QuickPasteRow("Release checklist", "Editor", func() bool { return true })
			kit.QuickPasteRow("Design notes", "Browser", func() bool { return false })
			kit.QuickPasteRow("Preview package ready for testing", "Terminal", func() bool { return false })
		})
	})
}

func (g *gallery) quickPasteRingFixture(kit uikit.Kit, tint style.Color) {
	dock := g.state
	if dock == "full" {
		dock = ""
	}
	categories := []uikit.QuickPasteRingItem{
		{Key: "text", Label: "Text", Active: func() bool { return true }},
		{Key: "image", Label: "Image", CompactLabel: "Img"},
		{Key: "file", Label: "File"},
		{Key: "link", Label: "Link"},
		{Key: "code", Label: "Code"},
		{Key: "video", Label: "Video", CompactLabel: "Vid"},
		{Key: "rich", Label: "Rich text", CompactLabel: "Rich"},
	}
	entries := []uikit.QuickPasteRingItem{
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
	kit.QuickPasteRings(dock, slots, tint, categories, func() []uikit.QuickPasteRingItem { return entries })
}
