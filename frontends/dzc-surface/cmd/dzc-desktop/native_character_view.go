package main

import (
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/controls"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/patterns"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/uikit"
)

type characterDisplayState struct {
	pending, disabled, readOnly bool
}

type characterDisplay struct {
	query, selected, visible *ui.Signal[string]
	status                   *ui.Signal[characterDisplayState]
	favorites, previews      *ui.Signal[uint64]
}

func newCharacterDisplay(query, selected, visible string) *characterDisplay {
	return &characterDisplay{
		query: ui.NewSignal(query), selected: ui.NewSignal(selected), visible: ui.NewSignal(visible),
		status:    ui.NewSignal(characterDisplayState{}),
		favorites: ui.NewSignal(uint64(0)), previews: ui.NewSignal(uint64(0)),
	}
}

type characterViewOptions struct {
	label, searchLabel string
	tabs               []uikit.CharacterTab
	motion             time.Duration
	onSelect           func(string)
	onEdit             func(bool)
	page               func(tab string, width func() float32)
}

func (display *characterDisplay) draw(c *ui.Context, kit uikit.Kit, toolbar *patterns.Toolbar, options characterViewOptions) {
	root := ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill))
	size := root.Size()
	root.Children(func() {
		kit.CharacterPanel(c, func() float32 { return size.Get().Width }, func(width func() float32) {
			selection := kit.CharacterTabStrip(c, options.label, options.tabs, display.selected,
				func() bool { return display.status.Get().disabled }, options.onSelect)
			display.drawCharacterPages(selection, options.motion, func() {
				toolbar.PanelSearch(display.query, controls.SearchFieldOptions{Label: options.searchLabel, Placeholder: options.searchLabel, OnEdit: options.onEdit})
			}, func(tab string) { options.page(tab, width) })
		})
	})
}

// drawCharacterPages leaves the tabs and search mounted while only the body
// enters when the next tab's data is available.
func (display *characterDisplay) drawCharacterPages(tabs controls.TabSelection, motion time.Duration, search func(), page func(string)) {
	ui.Show(func() bool { return display.visible.Get() != "favorites" }, func() {
		ui.Column().Style(style.Width(style.Fill), ui.Animate(&ui.Transition{
			Animation: ui.Animation{Duration: motion}, Opacity: true,
		}), style.Enter(style.Opacity(.75))).Children(search)
	})
	body := ui.Column().Role(ui.RoleTabPanel).
		Label(func() string { tab, _ := tabs.Active(); return tab.Label }).
		Busy(func() bool { return display.status.Get().pending }).
		Style(style.Width(style.Fill), style.Grow(1), style.Shrink(1), style.MinHeight(0), style.Overflow(style.Clip))
	ui.Watch(display.selected.Get, func(_, _ string) {
		_, trigger := tabs.Active()
		trigger.Controls(body)
	})
	body.Children(func() {
		ui.Dynamic(func() {
			tab := display.visible.Get()
			ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Shrink(1), style.MinHeight(0),
				ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: motion}, Opacity: true, Pose: true}),
				style.Enter(style.Y(5), style.Opacity(.75)),
			).Children(func() { page(tab) })
		})
	})
}
