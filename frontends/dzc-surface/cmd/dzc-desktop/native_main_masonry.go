package main

import (
	"math"
	"slices"
	"sort"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/skinlayout"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/patterns"
)

// Both viewports address entries, never groups of entries. In a waterfall
// there is no row number that can stand in for a selected or visible item.
type historyViewport interface {
	Valid() bool
	Bounds() ui.Rect
	ContentHeight() float32
	Visible() (int, int)
	Focus(...ui.FocusOptions)
	FocusVisible() bool
	FocusWithin() bool
	ScrollTo(int, s.Alignment, ...ui.Animation)
}

type historyViewportState struct {
	List     historyViewport
	vertical patterns.VirtualListState
}

func (v *historyViewportState) Reset() {
	if grid, ok := v.List.(*historyMasonry); ok {
		grid.requested = false
		grid.ScrollTo(0, s.Start)
		return
	}
	v.vertical.Reset()
}

// Keep geometry and stable IDs only. Text, decoded media and disclosure
// state retain their normal lifetimes in the history controller.
type masonryCell struct {
	id                  int64
	y, height, furthest float32
	lane                int
}

type masonrySpan struct{ first, end int }

// A tall card can still be visible long after the following cards in
// other lanes have scrolled out. Keep each lane's first visible index
// (one-based, zero means absent) for action placement and disclosure.
type historyVisible struct {
	masonrySpan
	leading [skinlayout.MaxColumns]int
}

type masonryKey struct {
	id    int64
	index int
}

type masonryAnchor struct {
	id    int64
	index int
	align s.Alignment
	inset float32
}

type historyMasonry struct {
	ui.Element
	body                  ui.Element
	scroll                *ui.ScrollState
	width                 *ui.Signal[float32]
	visible               *ui.Signal[historyVisible]
	mounted               *ui.Signal[masonrySpan]
	cells                 []masonryCell
	views                 map[masonryKey]ui.Element
	bottom                []float32
	gap, estimate, height float32
	layout                uint64
	anchor                masonryAnchor
	page                  patterns.PageKey
	requested             bool
}

// Break ties in reading order. Each card starts immediately after the
// previous card in its own column, including its measured outer margins.
// Only changed geometry triggers a new placement pass.
func (m *historyMasonry) pack() {
	clear(m.bottom)
	m.height = 0
	for i := range m.cells {
		column := 0
		for j, y := range m.bottom {
			if y < m.bottom[column] {
				column = j
			}
		}
		cell := &m.cells[i]
		cell.lane, cell.y = column, m.bottom[column]
		h := m.cardHeight(*cell)
		m.bottom[column] = cell.y + h + m.gap
		m.height = max(m.height, cell.y+h)
		cell.furthest = m.height
	}
}

func (m *historyMasonry) span(top, bottom float32) masonrySpan {
	// Starts and the running maximum bottom are monotone, even with a
	// tall image crossing several short entries in an adjacent lane.
	first := sort.Search(len(m.cells), func(i int) bool { return m.cells[i].furthest > top })
	end := sort.Search(len(m.cells), func(i int) bool { return m.cells[i].y >= bottom })
	return masonrySpan{first, max(first, end)}
}

func (m *historyMasonry) ContentHeight() float32          { return m.height }
func (m *historyMasonry) ContentSize() (float32, float32) { return 0, m.height }

func (m *historyMasonry) Visible() (int, int) {
	v := m.visible.Get()
	return v.first, v.end
}

func (m *historyMasonry) visibility(top, bottom float32) historyVisible {
	v := historyVisible{masonrySpan: m.span(top, bottom)}
	for i := v.first; i < v.end; i++ {
		c := m.cells[i]
		if v.leading[c.lane] == 0 && c.y+m.cardHeight(c) > top {
			v.leading[c.lane] = i + 1
		}
	}
	return v
}

func (n *nativeMain) historyRowVisible(index int) bool {
	m, ok := n.list.List.(*historyMasonry)
	if !ok {
		return true
	}
	v := m.visible.Peek()
	if index < v.first || index >= v.end || index >= len(m.cells) {
		return false
	}
	first := v.leading[m.cells[index].lane]
	return first != 0 && index+1 >= first
}

// At a width change or a late measurement above the viewport preserve
// a fully visible card and its distance from the top. Do not interfere
// with an explicit navigation request or with the live head of history.
func (m *historyMasonry) preserve(top float32) {
	if m.anchor.id != 0 || top <= 0 || len(m.cells) == 0 {
		return
	}
	i := sort.Search(len(m.cells), func(i int) bool { return m.cells[i].y >= top })
	if i == len(m.cells) {
		i--
	}
	c := m.cells[i]
	m.anchor = masonryAnchor{id: c.id, index: i, align: s.Start, inset: top - c.y}
}

func (m *historyMasonry) syncItems(count int, idAt func(int) int64, revision uint64, estimate float32) {
	// Reuse measured heights across pagination, reordering and insertion.
	// New IDs start with an estimate until they enter the overscan area.
	prefix := 0
	if revision == m.layout && estimate == m.estimate {
		for prefix < min(count, len(m.cells)) && m.cells[prefix].id == idAt(prefix) {
			prefix++
		}
		if prefix == len(m.cells) && prefix == count {
			m.body.Relayout()
			return
		}
	}
	if prefix < len(m.cells) {
		m.preserve(ui.Untrack(func() float32 {
			if _, _, pending := m.scroll.Target(); pending {
				return 0
			}
			return m.scroll.Y()
		}))
	}
	heights := make(map[int64]float32)
	if revision == m.layout {
		for _, cell := range m.cells[prefix:] {
			if cell.height > 0 {
				heights[cell.id] = cell.height
			}
		}
	}
	m.layout, m.estimate = revision, estimate
	m.cells = append(m.cells[:prefix], make([]masonryCell, count-prefix)...)
	if m.anchor.index >= prefix {
		m.anchor.index = -1
	}
	for i := prefix; i < count; i++ {
		id := idAt(i)
		m.cells[i] = masonryCell{id: id, height: heights[id]}
		if id == m.anchor.id {
			m.anchor.index = i
		}
	}
	if m.anchor.index < 0 {
		m.anchor = masonryAnchor{}
	}
	m.pack()
	m.mounted.Notify()
	m.body.Relayout()
}

func (m *historyMasonry) keys() []masonryKey {
	r := m.mounted.Get()
	end := min(len(m.cells), r.end)
	keys := make([]masonryKey, 0, max(0, end-r.first))
	for i := r.first; i < end; i++ {
		keys = append(keys, masonryKey{m.cells[i].id, i})
	}
	return keys
}

func (m *historyMasonry) ScrollTo(index int, align s.Alignment, animation ...ui.Animation) {
	if !m.Valid() {
		return
	}
	if index <= 0 && align == s.Start {
		m.anchor = masonryAnchor{}
		m.scroll.ScrollTo(0, 0, animation...)
		return
	}
	if index < 0 || index >= len(m.cells) {
		return
	}
	m.anchor = masonryAnchor{id: m.cells[index].id, index: index, align: align}
	m.body.Relayout()
}

func (m *historyMasonry) cardHeight(c masonryCell) float32 {
	if c.height > 0 {
		return c.height
	}
	return m.estimate
}

func (m *historyMasonry) anchorY(index int, viewH float32) float32 {
	cell := m.cells[index]
	y := cell.y + m.anchor.inset
	h := m.cardHeight(cell)
	switch m.anchor.align {
	case s.Center:
		y -= (viewH - h) / 2
	case s.End:
		y -= viewH - h
	}
	return max(0, min(y, m.height-viewH))
}

// Place is called when the viewport scrolls, changes width, or a mounted
// card changes size (e.g. OCR disclosure or an asynchronous thumbnail).
// ui.For owns the child lifetimes. Only visible entries plus a small
// overscan are mounted, regardless of the number of pages already read.
func (m *historyMasonry) Place(w, h float32) {
	shown := m.body.Shown()
	viewH := m.Element.LayoutBounds().H
	if w <= 0 || viewH <= 0 {
		return
	}
	cellW := max(1, (w-m.gap*float32(len(m.bottom)-1))/float32(len(m.bottom)))
	changed := m.width.Peek() != cellW
	if changed {
		m.width.Set(cellW)
		for i := range m.cells {
			m.cells[i].height = 0
		}
	}
	for key, view := range m.views {
		if key.index >= len(m.cells) || m.cells[key.index].id != key.id {
			continue
		}
		_, measured := view.MeasureWithin(cellW, 1e30)
		if measured > 0 && m.cells[key.index].height != measured {
			m.cells[key.index].height = measured
			changed = true
		}
	}
	if changed {
		m.preserve(shown.Y)
		m.pack()
	}
	top := shown.Y
	if m.anchor.id != 0 {
		i := m.anchor.index
		top = m.anchorY(i, viewH)
		if math.Abs(float64(top-shown.Y)) > 0.5 {
			m.scroll.ScrollTo(0, top)
		} else if m.cells[i].height > 0 {
			m.anchor = masonryAnchor{}
		}
	}
	m.visible.Set(m.visibility(top, top+viewH))
	pad := min(viewH, max(100, m.estimate*2))
	m.mounted.Set(m.span(max(0, top-pad), top+viewH+pad))
	for key, view := range m.views {
		if key.index >= len(m.cells) || m.cells[key.index].id != key.id {
			continue
		}
		cell := m.cells[key.index]
		view.Place(float32(cell.lane)*(cellW+m.gap), cell.y, cellW, cell.height)
	}
}

// Up/down follow the visible stack, left/right find the closest center
// in the adjoining column. In particular the next entry may be directly
// below the current one, even in a three-column layout.
func (m *historyMasonry) neighbor(index int, key ui.Key) int {
	if index < 0 || index >= len(m.cells) {
		return index
	}
	cur := m.cells[index]
	switch key {
	case ui.KeyUp, ui.KeyDown:
		step := 1
		if key == ui.KeyUp {
			step = -1
		}
		for i := index + step; i >= 0 && i < len(m.cells); i += step {
			if m.cells[i].lane == cur.lane {
				return i
			}
		}
	case ui.KeyHome:
		return 0
	case ui.KeyEnd:
		return len(m.cells) - 1
	case ui.KeyLeft, ui.KeyRight, ui.KeyPageUp, ui.KeyPageDown:
		lane := cur.lane
		target := cur.y + m.cardHeight(cur)/2
		switch key {
		case ui.KeyLeft:
			lane--
		case ui.KeyRight:
			lane++
		case ui.KeyPageDown:
			target += m.Bounds().H
		case ui.KeyPageUp:
			target -= m.Bounds().H
		}
		if lane < 0 || lane >= len(m.bottom) {
			return index
		}
		// Compare the two centers bracketing the target. Near the bottom of
		// a long history, avoid scanning every previous page on each keystroke.
		at := sort.Search(len(m.cells), func(i int) bool { return m.cells[i].y >= target })
		best, distance := index, math.MaxFloat64
		for _, step := range []int{-1, 1} {
			i := at
			if step < 0 {
				i--
			}
			for ; i >= 0 && i < len(m.cells); i += step {
				c := m.cells[i]
				if c.lane != lane {
					continue
				}
				delta := (c.y + m.cardHeight(c)/2) - target
				if d := math.Abs(float64(delta)); d < distance {
					best, distance = i, d
				}
				if delta*float32(step) >= 0 {
					break
				}
			}
		}
		return best
	}
	return index
}

func (n *nativeMain) masonryPageKey(list historyViewport, event ui.KeyEvent) bool {
	grid, ok := list.(*historyMasonry)
	if !ok || event.Mods != 0 || !grid.Focused() || n.hasHistoryDialog() || n.menuActive() || n.history.Count() == 0 {
		return false
	}
	switch event.Key {
	case ui.KeyHome, ui.KeyEnd, ui.KeyPageDown, ui.KeyPageUp:
		n.keyboard = true
		n.navigateHistory(n.historyArrowDelta(event.Key))
		n.syncNativeView()
		return true
	}
	return false
}

func (n *nativeMain) mountHistoryMasonry(grid historyGrid, options patterns.VirtualListOptions, draw func(int, func() bool, float32, bool)) *historyMasonry {
	p := n.presentation
	m := &historyMasonry{
		scroll: n.historyScroll, width: ui.NewSignal(float32(0)),
		visible: ui.NewSignal(historyVisible{}), mounted: ui.NewSignal(masonrySpan{}),
		views: make(map[masonryKey]ui.Element), bottom: make([]float32, grid.columns), gap: grid.branch.Gap,
	}
	n.list.vertical = patterns.VirtualListState{}
	n.list.List = m
	empty := func() bool { p.history.Get(); return n.history.Count() == 0 }
	m.Element = ui.ScrollView().Key("history-masonry").Role(ui.RoleList).Label(options.Label).
		Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill)).TrackScroll(m.scroll).Focusable().FocusRing(false).Hidden(empty)
	m.Element.Children(func() {
		m.body = ui.Box().Style(s.Width(s.Fill), s.MinWidth(0), s.Shrink(0)).Placer(m)
		ui.Effect(func() {
			p.history.Get()
			revision := p.historyLayout.Get()
			estimate := float32(115)
			if grid.branch.Compact(n.preferences["app.compact_mode"]) {
				estimate = 55
			}
			m.syncItems(n.history.Count(), n.history.IDAt, revision, estimate)
		})
		m.body.Children(func() {
			ui.For(m.keys, func(key masonryKey) int64 { return key.id }, func(key masonryKey) {
				leading := ui.NewMemo(func() bool {
					v := m.visible.Get()
					return slices.Contains(v.leading[:], key.index+1)
				})
				selected := ui.NewMemo(func() bool { return p.selected.Get() == key.id })
				cell := ui.Column().Style(s.Width(s.Fill), s.MinWidth(0)).Role(ui.RoleListItem).
					AccessSelected(selected.Get).PositionInSet(key.index+1, len(m.cells))
				m.views[key] = cell
				ui.OnCleanup(func() {
					if m.views[key] == cell {
						delete(m.views, key)
					}
				})
				cell.Children(func() {
					row := p.mountHistoryRow(key.id)
					ui.Dynamic(func() {
						p.history.Get()
						if key.index >= n.history.Count() || n.history.IDAt(key.index) != key.id {
							return
						}
						row.Get()
						draw(key.index, selected.Get, m.width.Get(), leading.Get())
					})
				})
			})
		})
	})
	ui.Show(empty, options.Empty)
	type demand struct {
		key   patterns.PageKey
		phase patterns.PagePhase
		end   bool
	}
	atEnd := func() bool { return !empty() && m.visible.Get().end >= n.history.Count() }
	ui.Watch(func() demand {
		page := options.Page()
		return demand{page.Key, page.Phase, atEnd()}
	}, func(next, _ demand) {
		if next.end && next.phase == patterns.PageReady && (!m.requested || next.key != m.page) {
			m.requested, m.page = true, next.key
			options.Page().OnRequest()
		}
	})
	ui.Dynamic(func() {
		page := options.Page()
		if !empty() && (page.Phase == patterns.PageFailed || page.Phase == patterns.PageLoading && atEnd()) {
			page.DrawStatus(page.Phase, nil)
		}
	})
	return m
}
