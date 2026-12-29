package quickpaste

import (
	"slices"
	"strconv"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/quickpaste"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/patterns"
)

var ringCategories = quickpaste.Categories

type ringMenu struct {
	single   bool
	model    *quickpaste.Controller
	view     *ui.Signal[*quickpaste.View]
	kind     *ui.Signal[string]
	selected *ui.Signal[int]
	slots    int
	hidden   func() string
	paste    func(*quickpaste.View)
	onKind   func(string) bool
	label    func(string) string
}

func newRingMenu(model *quickpaste.Controller, hidden func() string, paste func(*quickpaste.View)) *ringMenu {
	return &ringMenu{
		model: model, view: ui.NewSignal[*quickpaste.View](nil), kind: ui.NewSignal(""),
		selected: ui.NewSignal(-1), hidden: hidden, paste: paste,
	}
}

func ringCategory(kind string) string {
	return quickpaste.Category(kind)
}

func (m *ringMenu) indices(rows *quickpaste.View, kind string) []int {
	limit := m.slots
	indices := make([]int, 0, limit)
	for index := 0; index < rows.Len(m.model) && len(indices) < limit; index++ {
		row, current := rows.Row(m.model, index)
		if current && (m.single || ringCategory(row.Kind) == kind) {
			indices = append(indices, index)
		}
	}
	return indices
}

func (m *ringMenu) setSelected(index int) {
	m.model.Selected = index
	m.selected.Set(index)
}

func (m *ringMenu) selectCurrent(rows *quickpaste.View, kind string) *quickpaste.View {
	indices := m.indices(rows, kind)
	if slices.Contains(indices, m.model.Selected) {
		m.selected.Set(m.model.Selected)
		return rows
	}
	ready := m.model.CanSelect()
	selected := -1
	if len(indices) != 0 {
		selected = indices[0]
	}
	m.setSelected(selected)
	if m.model.CanSelect() != ready {
		return m.model.CaptureView(m.hidden())
	}
	return rows
}

// refresh follows a new set of Host rows or a change to the number of slots.
func (m *ringMenu) refresh(slots int) {
	m.slots = slots
	if !m.model.Visible {
		m.clear()
		return
	}
	rows := m.model.CaptureView(m.hidden())
	kind := m.kind.Peek()
	if !m.single && kind == "" {
		for index := range rows.Len(m.model) {
			row, ok := rows.Row(m.model, index)
			if candidate := ringCategory(row.Kind); ok && slices.Contains(ringCategories, candidate) {
				kind = candidate
				break
			}
		}
		m.kind.Set(kind)
	}
	m.view.Set(m.selectCurrent(rows, kind))
}

func (m *ringMenu) clear() {
	m.view.Peek().Revoke()
	m.view.Set(nil)
}

func (m *ringMenu) choose(kind string) {
	if m.kind.Peek() == kind && m.model.Error == "" || !m.model.Visible || m.model.PendingAction != "" {
		return
	}
	m.kind.Set(kind)
	if m.onKind != nil && m.onKind(kind) {
		return
	}
	rows := m.view.Peek()
	m.view.Set(m.selectCurrent(rows, kind))
}

func (m *ringMenu) move(delta int) {
	indices := m.indices(m.view.Peek(), m.kind.Peek())
	if len(indices) != 0 && m.model.CanSelect() {
		index := slices.Index(indices, m.model.Selected)
		m.setSelected(indices[min(len(indices)-1, max(0, index+delta))])
	}
}

func (m *ringMenu) shiftKind(delta int) {
	if m.single {
		m.move(delta)
		return
	}
	count := len(ringCategories)
	index := max(0, slices.Index(ringCategories, m.kind.Peek()))
	m.choose(ringCategories[(index+delta+count)%count])
}

func (m *ringMenu) selectEntry(rows *quickpaste.View, index int, activate bool) {
	row, current := rows.Row(m.model, index)
	if !current || !m.model.CanSelect() || !m.single && ringCategory(row.Kind) != m.kind.Peek() {
		return
	}
	m.setSelected(index)
	if activate {
		m.paste(rows)
	}
}

func (m *ringMenu) activate() {
	m.selectEntry(m.view.Peek(), m.model.Selected, true)
}

func (m *ringMenu) draw(dock patterns.RadialDock, slots int, fill style.Color, label, compact func(string) string) {
	m.label = label
	draw := patterns.RadialMenu
	if ui.Current().Preferences().ReduceMotion {
		draw = patterns.RadialMenuWithReducedMotion
	}
	if m.single {
		draw(patterns.RadialMenuOptions{Dock: dock, Fill: fill, Outer: patterns.RadialBand{Items: m.entries, Slots: slots}})
		return
	}
	categories := make([]patterns.RadialItem, 0, len(ringCategories))
	for _, kind := range ringCategories {
		choose := func() { m.choose(kind) }
		categories = append(categories, patterns.RadialItem{
			Key: kind, Label: label(kind), CompactLabel: compact(kind),
			Active: func() bool {
				active := m.kind.Get()
				return active == kind || active == "" && kind == ringCategories[0]
			},
			Select: choose, Hover: choose,
		})
	}
	draw(patterns.RadialMenuOptions{
		Dock: dock, Fill: fill,
		Inner: patterns.RadialBand{Items: func() []patterns.RadialItem { return categories }, Slots: len(categories)},
		Outer: patterns.RadialBand{Items: m.entries, Slots: slots},
	})
}

func (m *ringMenu) entries() []patterns.RadialItem {
	rows, kind := m.view.Get(), m.kind.Get()
	indices := m.indices(rows, kind)
	items := make([]patterns.RadialItem, 0, len(indices))
	for _, index := range indices {
		row, _ := rows.Row(m.model, index)
		title, detail := row.Text, row.SourceApp
		if row.Kind != "" && title == "["+row.Kind+"]" && m.label != nil {
			title = m.label(ringCategory(row.Kind))
		} else if row.Kind != "" && m.label != nil {
			detail = m.label(ringCategory(row.Kind))
		}
		items = append(items, patterns.RadialItem{
			Key: strconv.FormatInt(row.ID, 10), Label: title, Detail: detail,
			Active: func() bool { return m.selected.Get() == index },
			Select: func() { m.selectEntry(rows, index, true) },
			Hover:  func() { m.selectEntry(rows, index, false) },
		})
	}
	return items
}
