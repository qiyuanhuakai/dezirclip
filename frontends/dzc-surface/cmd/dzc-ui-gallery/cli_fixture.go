package main

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/patterns"
)

func (g *gallery) cliSettingsFixture(c *ui.Context) {
	const cli = `C:\Program Files\DezirClip`
	options := patterns.ToolSettingsOptions{
		Title: "Command-line tools", Description: "Run dzc to browse clipboard history.", HelpLabel: "Setting help",
		Fields:      []patterns.ToolField{{Label: "Installed CLI", Value: cli + `\dzc.exe`, Path: true}, {Label: "Version", Value: "0.2.0-beta.5"}},
		Status:      patterns.ToolStatus{Label: "PATH status", Value: "dzc (not on PATH)", Action: "Add to PATH"},
		GuidesTitle: "Agent guides", GuidesDescription: "Open a packaged guide to import it.", GuideOpenLabel: "Open guide",
		Guides: []patterns.ToolGuide{
			{Label: "CLI guide", Path: cli + `\skills\dzc-cli`, Fallback: "dzc-cli"},
			{Label: "Theme guide", Path: cli + `\skills\dezirclip-theme`, Fallback: "dezirclip-theme"},
		},
	}
	width := float32(500)
	switch g.state {
	case "narrow":
		width = 270
	case "registered":
		options.Status.Value, options.Status.Action = "dzc (configured for this user)", ""
	case "conflict":
		options.Status.Value, options.Status.Action = "dzc (another PATH copy)", ""
		options.Conflict = []patterns.ToolField{{Label: "Terminal CLI path", Value: `C:\Old tools\dzc.exe`, Path: true}, {Label: "Terminal CLI version", Value: "0.1.0"}}
	case "failed":
		options.Status.Value, options.Status.Action = "Could not read CLI status", "Retry"
		options.Guides[1].Path = ""
	}
	ui.Column().Style(s.Width(width)).Children(func() { g.form.ToolSettings(c, options) })
}
