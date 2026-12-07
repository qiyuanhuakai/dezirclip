package main

import (
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/uikit"
)

func (g *gallery) renderHistoryList(c *ui.Context, kit uikit.Kit) {
	rows := []struct{ Source, Time, Summary string }{
		{"Editor", "12:30", "Copied from the active editor"},
		{"Browser", "12:28", "Release checklist and verification notes"},
		{"Terminal", "12:25", "Preview package ready for testing"},
	}
	keys := make([]any, len(rows))
	for i := range rows {
		keys[i] = i
	}
	selected := ui.NewSignal[any](g.historySelected)
	ui.Column().Style(style.Width(style.Percent(100)), style.Height(320)).Children(func() {
		kit.HistoryList(&g.historyList, uikit.HistoryListOptions{
			Items: func() []any { return keys }, Label: "Clipboard history",
			Row: func(row ui.ListRow) {
				index := row.Index()
				item := rows[index]
				row.Element().Label(item.Summary)
				ui.Dynamic(func() {
					kit.HistoryCard(c, uikit.HistoryCardOptions{
						Source: item.Source, Time: item.Time, Summary: item.Summary, Selected: row.Selected(),
						Activate: func() { selected.Set(index) },
						Actions:  []uikit.HeaderAction{{Icon: "pin", Label: "Pin"}, {Icon: "tag", Label: "Tags"}, {Icon: "hide", Label: "Delete"}},
					})
				})
			},
		})
		g.historyList.List.Select(selected)
	})
}
