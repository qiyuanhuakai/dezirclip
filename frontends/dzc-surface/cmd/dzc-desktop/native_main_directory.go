package main

import (
	"fmt"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/controls"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/paint"
)

// A ruled layout has an index of sections and a permanent switcher while
// reading. Both use the same open signals as the ordinary accordion. A
// breakpoint change may temporarily bring two open sheets into one column.
func (n *nativeMain) settingsDirectory(c *ui.Context, panes []nativeSettingsPane, columns bool, form nativeAccordion) {
	if !columns {
		n.settingsDirectoryColumn(c, panes, 0, false, form, n.settingsStackScroll)
		return
	}
	// Follow the same reading order on both sides of the breakpoint.
	var groups [2][]nativeSettingsPane
	for i, pane := range panes {
		groups[i%2] = append(groups[i%2], pane)
	}
	ui.Row().Style(s.Width(s.Fill), s.Grow(1), s.Basis(0), s.MinHeight(0), s.Align(s.Stretch), s.Gap(4)).Children(func() {
		n.settingsDirectoryColumn(c, groups[0], 0, true, form, n.settingsStackScroll)
		n.settingsDirectoryColumn(c, groups[1], 1, true, form, n.settingsScroll)
	})
	ui.Box().Style(s.Width(s.Fill), s.Padding(0, 8, 6)).Children(func() { n.settingsFooter(c, true) })
}

func (n *nativeMain) settingsDirectoryColumn(c *ui.Context, panes []nativeSettingsPane, start int, split bool, form nativeAccordion, scroll *ui.ScrollState) {
	open := n.settingsOpen
	number := func(i int) int {
		if split {
			return 2*i + start + 1
		}
		return i + 1
	}
	reading := ui.NewMemo(func() bool {
		for _, pane := range panes {
			if open[pane.ID].Get() {
				return true
			}
		}
		return false
	})
	selectPane := func(id string) {
		for _, pane := range panes {
			open[pane.ID].Set(pane.ID == id)
		}
		scroll.ScrollTo(0, 0)
	}
	ui.Column().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.MinHeight(0), s.Align(s.Stretch)).Children(func() {
		ui.Show(reading.Get, func() {
			ui.Row().Style(s.Width(s.Fill), s.Gap(3), s.Padding(8, 9, 3)).Children(func() {
				directoryTab(n.text("settings_directory_index"), controls.Glyph("List"), nil, split, func() { selectPane("") })
				for _, pane := range panes {
					icon, _ := n.directoryItem(pane.ID)
					directoryTab(pane.Label, icon, open[pane.ID].Get, split, func() { selectPane(pane.ID) })
				}
			})
		})
		ui.ScrollView().Key("settings-file-"+panes[0].ID).TrackScroll(scroll).
			Style(s.Width(s.Fill), s.Grow(1), s.MinHeight(0), s.Padding(10, 9), s.Gap(9)).Children(func() {
			ui.Show(func() bool { return !reading.Get() }, func() {
				step := 2
				if split {
					step = 1
				}
				for i := 0; i < len(panes); i += step {
					ui.Row().Style(s.Width(s.Fill), s.Gap(9), s.Align(s.Stretch)).Children(func() {
						for j, pane := range panes[i:min(i+step, len(panes))] {
							icon, summary := n.directoryItem(pane.ID)
							directoryCard(c, form.cover, number(i+j), pane.Label, icon, summary, split, func() { selectPane(pane.ID) })
						}
					})
				}
			})
			for i, pane := range panes {
				expanded := open[pane.ID]
				ui.Show(expanded.Get, func() {
					ui.Box().Style(s.Width(s.Fill)).Children(func() {
						form.Section(c, pane.Label, expanded, nil, pane.draw)
						directoryNumber(number(i)).Style(s.Position(s.Absolute), s.Left(13), s.Top(11)).PassThrough(true)
					})
				})
			}
			if !split {
				n.settingsFooter(c, false)
			}
		})
	})
}

func (n *nativeMain) directoryItem(id string) (*ui.SVG, string) {
	switch id {
	case "clipboard":
		return controls.Glyph("ListChecks"), n.text("settings_directory_clipboard")
	case "general":
		return controls.Glyph("Settings"), n.text("settings_directory_general")
	case "privacy":
		return controls.Glyph("ShieldCheck"), n.text("settings_directory_privacy")
	case "applications":
		return controls.Glyph("ExternalLink"), n.text("settings_directory_applications")
	case "appearance":
		return controls.Glyph("Blend"), n.text("settings_directory_appearance")
	case "tools":
		return controls.Glyph("Scan"), n.text("settings_directory_tools")
	case "data":
		return controls.Glyph("FileArchive"), n.text("settings_directory_data")
	default:
		return controls.Glyph("CircleHelp"), n.text("settings_directory_about")
	}
}

func directoryNumber(index int) ui.Element {
	return ui.Row().Style(s.Width(29), s.Height(22), s.Align(s.Center), s.Justify(s.Center),
		s.Background(s.Palette.Accent), s.Radius(2)).Children(func() {
		ui.Text(fmt.Sprintf("%02d", index)).Style(s.TextColor(s.Palette.AccentText), s.FontSize(12), s.FontWeight(700)).PassThrough(true)
	})
}

func directoryCard(c *ui.Context, program *paint.Program, index int, title string, icon *ui.SVG, summary string, split bool, choose func()) {
	button := ui.ButtonBase().Label(title).Description(summary).FocusRing(true).OnClick(choose)
	button.Style(s.Basis(0), s.MinWidth(0), s.Grow(1), s.Align(s.Center),
		s.Padding(13, 14), s.Gap(14), s.Radius(4), s.Cursor(s.CursorPointer))
	if program != nil {
		paint.Bind(c, button, func(*paint.Surface) paint.Frame {
			palette := c.Theme()
			face := func(fill, stroke s.Color) paint.Face {
				return paint.Face{Fill: fill, Border: stroke, Widths: [4]float32{1, 1, 1, 1}}
			}
			return paint.Frame{Program: program, Normal: face(palette.Surface, palette.Border), Hover: face(palette.Selection, palette.Accent), Pressed: face(palette.SurfacePressed, palette.Focus), State: paint.State{Focus: button.FocusVisible()}}
		})
	} else {
		button.Style(s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Background(s.Palette.Surface),
			s.Hover(s.BorderColor(s.Palette.Accent), s.Background(s.Palette.Selection)),
			s.Pressed(s.BorderColor(s.Palette.Focus)),
			ui.Animate(&ui.Transition{Colors: true, Animation: ui.Animation{Duration: 110 * time.Millisecond}}))
	}
	button.Children(func() {
		if split {
			ui.Column().Style(s.Gap(8), s.Align(s.Center), s.NoShrink(true)).PassThrough(true).Children(func() {
				directoryNumber(index)
				ui.Icon(icon).Style(s.Width(20), s.Height(20), s.TextColor(s.Palette.Accent))
			})
			ui.Box().Style(s.Width(1), s.Height(48), s.Background(s.Palette.Border)).PassThrough(true)
		}
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(7)).PassThrough(true).Children(func() {
			if !split {
				ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.SpaceBetween)).Children(func() {
					directoryNumber(index)
					ui.Icon(icon).Style(s.Width(19), s.Height(19), s.TextColor(s.Palette.Accent))
				})
			}
			ui.Text(title).Style(s.FontWeight(700), s.FontSize(15), s.TextColor(s.Palette.Text), s.Wrap(true))
			ui.Text(summary).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.Wrap(true))
		})
		if split {
			ui.Icon(controls.Glyph("ChevronRight")).Style(s.Width(15), s.Height(15), s.TextColor(s.Palette.TextMuted)).PassThrough(true)
		}
	})
}

func directoryTab(label string, icon *ui.SVG, selected func() bool, wide bool, choose func()) {
	home := selected == nil
	if home {
		selected = func() bool { return false }
	}
	button := ui.ButtonBase().Label(label).Tooltip(label).AccessSelected(selected).FocusRing(true).OnClick(choose)
	button.Style(s.Height(32), s.Radius(3), s.Align(s.Center), s.Justify(s.Center), s.Gap(5), s.MinWidth(0), s.Cursor(s.CursorPointer),
		s.Dynamic(func() s.Attr {
			if selected() {
				return s.Of(s.Background(s.Palette.Accent), s.TextColor(s.Palette.AccentText))
			}
			return s.Of(s.Background(s.Palette.Surface), s.TextColor(s.Palette.Accent), s.Hover(s.Background(s.Palette.Selection)))
		}))
	if wide && home {
		button.Style(s.Width(32))
	} else {
		button.Style(s.Basis(0), s.Grow(1))
	}
	button.Children(func() {
		glyph := ui.Icon(icon).Style(s.Width(16), s.Height(16), s.NoShrink(true)).PassThrough(true)
		if wide && !home {
			// A column can be as narrow as 340 DIP. Keep whole labels
			// where they fit, with the icon and tooltip as a compact target.
			size := button.Size()
			font := s.FontSize(12)
			textWidth := ui.ShapeText(label, font, 0).Width + 8
			glyph.Hidden(func() bool {
				width := size.Get().Width
				return width >= textWidth && width < textWidth+21
			})
			ui.Text(label).Style(font, s.MinWidth(0), s.SingleLine(true)).PassThrough(true).
				Hidden(func() bool { return size.Get().Width < textWidth })
		}
	})
}
