package main

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/controls"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/patterns"
)

func (g *gallery) captureActionsFixture(c *ui.Context) {
	width := float32(500)
	if g.state == "narrow" {
		width = 240
	}
	ui.Column().Style(s.Width(width)).Children(func() {
		g.form.Row(c, patterns.FormRowOptions{}).Style(s.MinHeight(34), s.ColumnSpan(-1)).Children(func() {
			g.form.Label(c, "Capture settings").Style(s.Wrap(true))
		})
		camera := controls.Glyph("Camera")
		g.form.CommandRow(c, "Capture now", "", []patterns.FormCommand{
			{Label: "Capture region", Icon: camera, Disabled: g.state == "disabled"},
			{Label: "Capture full screen", Icon: camera, Disabled: g.state == "disabled"},
		})
	})
}

func (g *gallery) captureEngineFixture(c *ui.Context) {
	var status string
	retry := "Retry"
	var available, disabled bool
	switch g.state {
	case "available":
		status, available = "Tesseract (Available)", true
	case "unavailable":
		status = "Tesseract (Not available)"
	case "failed":
		status = "Could not check the OCR engine"
	case "loading":
		status, retry, disabled = "Loading…", "Processing…", true
	}
	ui.Column().Style(s.Width(430)).Children(func() {
		g.form.Row(c, patterns.FormRowOptions{}).Style(s.ColumnSpan(-1)).Children(func() {
			g.form.DetailLabel(c, "OCR engine status")
			patterns.StatusActions(status, available, func() { g.form.CompactAction(c, retry, disabled) })
		})
	})
}
