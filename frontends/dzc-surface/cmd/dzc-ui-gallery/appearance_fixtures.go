package main

import (
	"fmt"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/controls"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/patterns"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/uikit"
)

func (g *gallery) themeManagerFixture(c *ui.Context) {
	width := float32(330)
	imported := "Studio theme"
	if g.state == "wide" {
		width = 500
	} else if g.state == "narrow" {
		width = 220
		imported = "Studio glass with higher contrast and softer colors"
	}
	active := "macos"
	if g.state == "imported" {
		active = "custom:studio"
	}
	selected := ui.NewSignal(active)
	ui.Column().Style(s.Width(width)).Children(func() {
		g.form.ChoiceLibrary(c, func() float32 { return width }, patterns.ChoiceLibraryOptions{
			Label: "Visual theme", DefaultLabel: "Built-in themes", CustomLabel: "Imported themes", Active: selected.Get,
			Defaults: []controls.RadioOption{
				{Value: "retro", Label: "Retro"}, {Value: "mica", Label: "Mica"}, {Value: "acrylic", Label: "Acrylic"},
				{Value: "liquid-glass", Label: "Liquid Glass"}, {Value: "macos", Label: "FlatWhite"}, {Value: "scifi", Label: "Sci-Fi"},
			},
			Custom: func() []controls.RadioOption {
				return []controls.RadioOption{{Value: "custom:studio", Label: imported}}
			},
			AddLabel: "Import theme", ShareLabel: "Export theme", RemoveLabel: "Remove theme",
			OnChange: selected.Set,
		})
	})
}

func (g *gallery) backgroundSettingsFixture(c *ui.Context, kit uikit.Kit) {
	options := patterns.FileChoiceOptions{Label: "Custom background", ChooseLabel: "Choose background", ClearLabel: "Clear background"}
	if g.state == "saved" {
		options.ChooseLabel = "Change background"
		options.Filename = func() string { return "Workspace wallpaper.png" }
	}
	ui.Column().Style(s.Width(330)).Children(func() {
		g.form.FileChoice(c, options, func() {
			g.form.Row(c, patterns.FormRowOptions{Stacked: true, Last: true}).Children(func() {
				opacity := ui.NewSignal(65.0)
				ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
					g.form.Label(c, "Background opacity").Style(s.Grow(1))
					ui.Text(func() string { return fmt.Sprintf("%.0f%%", opacity.Get()) }).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
				})
				kit.Slider(opacity, 0, 100, 1, "Background opacity").Style(s.Width(s.Fill))
			})
		})
	})
}
