package main

import (
	"fmt"
	"slices"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/skinlayout"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/controls"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/patterns"
)

func (n *nativeMain) activeLayout() *skinlayout.Layout {
	if n.importedTheme == nil || n.theme == "" || n.preferences[skinlayout.Setting] != n.theme {
		return nil
	}
	return n.importedTheme.layout
}

func (n *nativeMain) layoutShape() *skinlayout.Shape {
	if l := n.activeLayout(); l != nil {
		return l.Window
	}
	return nil
}

func (n *nativeMain) ruledLayout() bool {
	return n.activeLayout() != nil && n.importedTheme.ruled
}

// The resizable window already clips its paint with the requested radius.
// A client-only input region makes Windows pass presses at the non-client
// resize borders (and the transparent tips of the corners) to other apps.
// Keep the native frame for ordinary windows. A cutout path still needs
// precise hit testing, as do the separate non-resizable quick panels.
func (n *nativeMain) mainInputShape() *skinlayout.Shape {
	if shape := n.layoutShape(); shape != nil && shape.Kind == "path" {
		return shape
	}
	return nil
}

func (n *nativeMain) layoutSummary(c *ui.Context) {
	if n.importedTheme == nil || n.importedTheme.layout == nil {
		return
	}
	layout := n.importedTheme.layout
	summary := func(wide bool) string {
		b := &layout.Narrow
		if wide {
			b = &layout.Wide
		}
		nav := n.text("layout_top")
		if b.Side {
			nav = n.text("layout_left")
			if b.Last {
				nav = n.text("layout_right")
			}
		} else if b.Last {
			nav = n.text("layout_bottom")
		}
		list := n.text("layout_list")
		if b.Mode == "compact" {
			list = n.text("compact_mode")
		}
		if b.MaxColumns > 1 {
			list = fmt.Sprintf(n.text("layout_grid"), b.MaxColumns)
		}
		settings := n.text("layout_auto")
		if b.Settings != nil {
			switch b.Settings.Mode {
			case "single":
				settings = n.text("layout_stack")
			case "columns":
				settings = n.text("layout_columns")
			case "rail":
				settings = n.text("layout_rail")
			}
		}
		result := nav + " · " + list + " · " + settings
		if b.Toolbar != nil {
			result += fmt.Sprintf(n.text("layout_visible"), b.Toolbar.Visible)
		}
		return result
	}
	n.settingsForm().Label(c, n.text("layout_title")).Style(s.MarginTop(12))
	n.platformHint("wide-layout", fmt.Sprintf("≥ %d DIP   %s", layout.Breakpoint, summary(true)))
	n.platformHint("narrow-layout", fmt.Sprintf("< %d DIP   %s", layout.Breakpoint, summary(false)))
	if q := layout.QuickPaste; q != nil {
		label := n.text("quick_paste_layout_list")
		switch q.Mode {
		case "ring":
			label = n.text("quick_paste_layout_ring")
		case "single-ring":
			label = n.text("layout_single_ring")
		}
		n.platformHint("quick-layout", n.text("quick_paste_layout")+" · "+label+"   "+n.text("layout_precedence"))
	}
}

func (n *nativeMain) layoutSetting(c *ui.Context) {
	if n.importedTheme == nil || n.importedTheme.layout == nil {
		return
	}
	applied := n.activeLayout() != nil
	label, value := n.text("layout_apply"), n.theme
	if applied {
		label, value = n.text("layout_restore"), skinlayout.Standard
	}
	busy := nativeSettingsValue(n, func() bool {
		return n.preferenceUnavailable(skinlayout.Setting) || n.preferenceBusy("app.theme") || n.appearanceChanging()
	})
	n.settingsForm().Action(c, label, nil, false).Key("layout-toggle").Disabled(busy.Get).
		OnClick(n.viewAction(func() { n.saveSetting(skinlayout.Setting, value) }))
}

// The title and the close button always stay in product chrome. Only
// existing history commands can move or overflow to this menu.
func (n *nativeMain) navigation(c *ui.Context, t *patterns.Toolbar, b *skinlayout.Branch) {
	ui.Dynamic(func() {
		state := n.presentation.chrome.Get()
		if state.pane != paneHistory {
			return
		}
		actions := n.nativeHeaderChrome(state).Actions
		ids := []string{"pin", "clear"}
		if state.showTags {
			ids = append(ids, "tags")
		}
		if state.showEmoji {
			ids = append(ids, "emoji")
		}
		ids = append(ids, "settings")
		if len(actions) != len(ids)+1 {
			return
		}
		groups := [][]string{ids}
		dense, limit := false, len(ids)
		if b.Toolbar != nil {
			groups, limit, dense = b.Toolbar.Groups, b.Toolbar.Visible, b.Toolbar.Dense
		}
		var shown, overflow []patterns.ToolbarAction
		breaks := map[int]bool{}
		for _, group := range groups {
			first := true
			for _, id := range group {
				i := slices.Index(ids, id)
				if i < 0 {
					continue
				}
				if len(shown) >= limit {
					overflow = append(overflow, actions[i])
					continue
				}
				if first && len(shown) > 0 {
					breaks[len(shown)] = true
				}
				first = false
				shown = append(shown, actions[i])
			}
		}
		gap := float32(6)
		if dense {
			gap = 3
		}
		buttons := func() {
			for i, a := range shown {
				if breaks[i] {
					if b.Side {
						ui.Box().Style(s.Height(gap))
					} else {
						ui.Box().Style(s.Width(gap))
					}
				}
				if b.Side {
					ui.Column().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(2)).Children(func() {
						t.NavigationButton(c, a)
						ui.Text(a.Label).Style(s.FontSize(11), s.MaxWidth(b.Rail-8), s.SingleLine(true)).Tooltip(a.Label)
					})
				} else {
					t.NavigationButton(c, a)
				}
			}
			if len(overflow) > 0 {
				t.NavigationMenu(c, &n.menu, patterns.ToolbarAction{Icon: controls.Glyph("Ellipsis"), Label: n.text("layout_more")}, func() []controls.ContextAction {
					out := make([]controls.ContextAction, 0, len(overflow))
					for _, a := range overflow {
						out = append(out, controls.ContextAction{Label: a.Label, Disabled: a.Disabled, Run: a.Run})
					}
					return out
				})
			}
		}
		if b.Side {
			ui.ScrollView().Key("layout-navigation").Style(s.Width(b.Rail), s.Height(s.Fill), s.Shrink(0)).Children(func() {
				ui.Column().Style(s.Width(s.Fill), s.Padding(6, 0), s.Gap(gap), s.Align(s.Center)).Children(buttons)
			})
		} else {
			ui.Row().Key("layout-navigation").Style(s.Width(s.Fill), s.Gap(gap), s.Align(s.Center), s.Justify(s.Center), s.Wrap(true), s.Padding(2, 0)).Children(buttons)
		}
	})
}

type historyGrid struct {
	branch  *skinlayout.Branch
	columns int
}

func (n *nativeMain) historyLayout(c *ui.Context, t *patterns.Toolbar, width func() float32) {
	layout := n.activeLayout()
	if layout == nil {
		if n.gridColumns > 1 {
			n.captureHistoryAnchor()
		}
		n.historyView(c, t, width)
		return
	}
	ui.DynamicOn(func() historyGrid {
		w := width()
		b := layout.At(w)
		return historyGrid{b, b.Columns(w)}
	}, func(grid historyGrid) {
		n.captureHistoryAnchor()
		b := grid.branch
		if b == nil {
			ui.Text(n.text("layout_fallback")).Role(ui.RoleStatus).Style(s.Wrap(true), s.FontSize(11))
			n.historyView(c, t, width)
			return
		}
		container := ui.Column
		if b.Side {
			container = ui.Row
		}
		container().Key("layout-body").Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(0), s.Padding(b.Padding), s.Align(s.Stretch)).Children(func() {
			if !b.Last {
				n.navigation(c, t, b)
			}
			ui.Column().Style(s.Grow(1), s.MinWidth(0), s.MinHeight(0)).Children(func() {
				n.historyView(c, t, func() float32 {
					return (b.ContentWidth(width()) - float32(grid.columns-1)*b.Gap) / float32(grid.columns)
				}, grid)
				if b.Activity {
					ui.Show(func() bool { return n.presentation.status.Get().busy }, func() {
						ui.Text(n.text("common_loading")).Role(ui.RoleStatus).PassThrough(true).
							Style(s.Position(s.Absolute), s.Top(3), s.Right(6), s.Background(s.Palette.Surface), s.Padding(3, 7), s.Radius(8))
					})
				}
			})
			if b.Last {
				n.navigation(c, t, b)
			}
		})
	})
}

func (grid historyGrid) order() patterns.CardOrder {
	if grid.branch == nil || len(grid.branch.Card) == 0 {
		return nil
	}
	order := make(patterns.CardOrder, len(grid.branch.Card))
	for i, slot := range grid.branch.Card {
		order[i] = patterns.CardPart(slot)
	}
	return order
}

// MyGo mounts the replacement before disposing the former list. Snapshot
// the first visible *item* while the original indices are still meaningful,
// then align its new row once the replacement viewport has been measured.
func (n *nativeMain) captureHistoryAnchor() {
	list := n.list.List
	n.historyAnchor, n.gridHadFocus = 0, false
	if list == nil || n.tagLibrary != nil {
		return
	}
	first, end := list.Visible()
	if index := first * max(1, n.gridColumns); first < end && index >= 0 && index < n.history.Count() {
		n.historyAnchor = n.history.IDAt(index)
		n.historyScroll = ui.NewScrollState()
		n.historyAnchorGeneration = n.history.Generation()
		n.gridHadFocus = list.Element.FocusWithin()
	}
}

func (n *nativeMain) trackHistoryViewport(c *ui.Context, columns int) {
	list := n.list.List
	generation := n.history.Generation()
	id, focus := n.historyAnchor, n.gridHadFocus
	n.historyAnchor, n.gridHadFocus = 0, false
	if id <= 0 || generation != n.historyAnchorGeneration || n.tagLibrary != nil {
		return
	}
	c.Post(func() {
		if n.list.List != list || !list.Valid() || generation != n.history.Generation() || n.historyCovered() {
			return
		}
		if i := n.historyIndex(id); i >= 0 {
			if focus && !n.hasHistoryDialog() {
				list.Focus()
			}
			list.ScrollTo(i/columns, s.Start)
		}
	})
}
