package main

import (
	"math"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/patterns"
)

func TestMasonryTallCardCrossesShortNeighbors(t *testing.T) {
	m := &historyMasonry{bottom: make([]float32, 2), gap: 6}
	for _, h := range []float32{300, 35, 51, 42, 160, 40, 68} {
		m.cells = append(m.cells, masonryCell{id: int64(len(m.cells) + 1), height: h})
	}
	m.pack()
	for i, want := range []float32{0, 0, 41, 98, 146, 306, 312} {
		if got := m.cells[i].y; got != want {
			t.Fatalf("card %d starts at %g, want %g", i, got, want)
		}
	}
	if m.height != 380 || m.neighbor(0, ui.KeyDown) != 5 || m.neighbor(4, ui.KeyUp) != 3 || m.neighbor(3, ui.KeyLeft) != 0 {
		t.Fatalf("incorrect columns or keyboard positions: %v", m.cells)
	}
	// The first item is visible at the same time as the fifth, but the
	// three in between must already be hidden again.
	m.visible = ui.NewSignal(m.visibility(140, 260))
	n := &nativeMain{}
	n.list.List = m
	for i := range m.cells {
		if n.historyRowVisible(i) != (i == 0 || i == 4) {
			t.Fatalf("wrong disclosure lifetime for card %d", i)
		}
	}
}

func masonryFixture(t *testing.T, count int, compact bool) (*nativeMain, *ui.Tester, *historyMasonry) {
	t.Helper()
	n := layoutWindow(t, "history")
	n.session = t.Context()
	n.cardTagColors = map[string]string{}
	if compact {
		n.preferences["app.compact_mode"] = "true"
	}
	n.preferences["app.clipboard_item_font_size"] = "18"
	n.preferences[protocol.SettingArrowKeySelection] = "true"
	rows := make([]protocol.DesktopEntry, count)
	samples := []string{"设计稿 · 一", strings.Repeat("样张与信纸装订预览", 8), "短", "再版", "C:\\Users\\Lin\\Documents\\Airpost-Express\\source\\theme.json", "https://example.org/" + strings.Repeat("spring/print/", 6)}
	for i := range rows {
		text := samples[i%len(samples)]
		rows[i] = protocol.DesktopEntry{Id: int64(i + 1), Preview: text, Content: text, SourceApp: "Editor", ContentType: "text", Tags: []string{}}
	}
	setHistoryRows(&n.history, rows, uint64(count))
	n.history.SelectIndex(0)
	v := ui.NewTester(n.windowContent(), 880, 640)
	v.SetScale(1.5)
	v.Advance(time.Second)
	m, ok := n.list.List.(*historyMasonry)
	if !ok || n.gridColumns != 2 || len(m.cells) != count {
		t.Fatalf("viewport %T, columns %d", n.list.List, n.gridColumns)
	}
	return n, v, m
}

func TestMasonryMeasuresCompleteLinesAndFillsColumns(t *testing.T) {
	for _, compact := range []bool{true, false} {
		n, v, m := masonryFixture(t, 60, compact)
		// A 40 DIP hard cap used to cut the second 18px line in half.
		if h := m.cells[1].height - m.cells[0].height; h < 17 {
			t.Fatalf("compact=%t lost second line (%v): %v", compact, h, m.cells[:6])
		}
		check := func() {
			t.Helper()
			ends := [2]float32{}
			for i := range 8 {
				c := m.cells[i]
				r := m.views[masonryKey{c.id, i}].Bounds()
				if c.y != min(ends[0], ends[1]) || ends[c.lane] != c.y || r.H != c.height || c.height <= 0 || r.X < m.Bounds().X-1 || r.X+r.W > m.Bounds().X+m.Bounds().W+1 {
					t.Fatalf("compact=%t card %d has a gap, overlap or overflow: %+v in %+v, ends %v", compact, i, c, r, ends)
				}
				ends[c.lane] = c.y + c.height + m.gap
			}
		}
		check()
		rows := historyFixtureRows(&n.history)
		rows[0].Preview, rows[0].Content = rows[1].Preview, rows[1].Content
		before := m.cells[0].height
		setHistoryRows(&n.history, rows)
		n.syncHistoryView()
		v.Advance(time.Second)
		if m.cells[0].height <= before {
			t.Fatal("changed content kept the previous height")
		}
		check()
	}
}

func TestMasonryNavigationScrollAndReflow(t *testing.T) {
	n, v, m := masonryFixture(t, 2200, true)
	assertVisible := func(i int) {
		t.Helper()
		v.Advance(time.Second)
		if !n.historyRowVisible(i) || m.anchor.id != 0 || len(m.views) > 150 || len(n.presentation.rows) > 150 {
			t.Fatalf("wanted %d, visible %+v, anchor %+v; mounted %d/%d", i, m.visible.Get(), m.anchor, len(m.views), len(n.presentation.rows))
		}
	}
	n.keyboard = true
	m.Focus()
	v.Advance(time.Second)
	for _, key := range []ui.Key{ui.KeyRight, ui.KeyDown, ui.KeyLeft, ui.KeyUp, ui.KeyPageDown, ui.KeyEnd, ui.KeyPageUp, ui.KeyHome} {
		want := m.neighbor(n.history.SelectedIndex(), key)
		v.Key(0, key)
		assertVisible(want)
		if got := n.history.SelectedIndex(); got != want {
			t.Fatalf("key %v selected %d want %d", key, got, want)
		}
	}
	for _, i := range []int{1050, 2199, 120, 0, 600} {
		m.ScrollTo(i, style.Center)
		assertVisible(i)
	}
	y := m.scroll.Y()
	v.Scroll(m.Bounds().Center(), 0, 135)
	v.Advance(time.Second)
	if m.scroll.Y() <= y+30 {
		t.Fatalf("wheel stuck at %v after jump to %v", m.scroll.Y(), y)
	}
	first, _ := m.Visible()
	for first < len(m.cells) && m.cells[first].y < m.scroll.Y() {
		first++
	}
	offset := m.cells[first].y - m.scroll.Y()
	v.Resize(810, 640)
	assertVisible(first)
	if delta := m.cells[first].y - m.scroll.Y() - offset; math.Abs(float64(delta)) > 1 {
		t.Fatalf("resize moved the first full card by %v DIP", delta)
	}
	n.list.Reset()
	assertVisible(0)
}

func TestMasonryPaginationRetainsMeasurementsAndDeduplicatesRequests(t *testing.T) {
	n := layoutWindow(t, "history")
	n.presentation = newNativePresentation()
	n.historyScroll = ui.NewScrollState()
	load := func(count int) {
		rows := make([]protocol.DesktopEntry, count)
		for i := range rows {
			rows[i].Id = int64(i + 1)
		}
		setHistoryRows(&n.history, rows, uint64(count))
		n.syncHistoryView()
	}
	load(200)
	var calls []int
	var m *historyMasonry
	v := ui.NewTester(func() {
		ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
			m = n.mountHistoryMasonry(historyGrid{columns: 2, branch: n.activeLayout().At(880)}, patterns.VirtualListOptions{
				Empty: func() { ui.Text("empty history") },
				Page: func() patterns.VirtualListPage {
					n.presentation.history.Get()
					count := n.history.Count()
					return patterns.VirtualListPage{Key: patterns.PageKey{Position: uint64(count)}, Phase: patterns.PageReady, OnRequest: func() { calls = append(calls, count) }}
				},
			}, func(index int, _ func() bool, _ float32, _ bool) {
				ui.Box().Style(style.Height(float32(32 + (index%5)*15)))
			})
		})
	}, 650, 300)
	v.Advance(time.Second)
	if len(calls) != 0 {
		t.Fatalf("premature demand %v", calls)
	}
	for _, length := range []int{200, 240} {
		load(length)
		v.Advance(time.Second)
		if m.cells[0].height != 32 {
			t.Fatalf("lost earlier measurements: %+v", m.cells[0])
		}
		m.ScrollTo(length-1, style.End)
		v.Advance(time.Second)
		n.syncHistoryView()
		v.Advance(time.Second)
		if !n.historyRowVisible(length - 1) {
			t.Fatalf("last item not visible after loading %d", length)
		}
	}
	if len(calls) != 2 || calls[0] != 200 || calls[1] != 240 {
		t.Fatalf("unexpected requests %v", calls)
	}
	n.list.Reset()
	load(0)
	v.Advance(time.Second)
	if !v.HasText("empty history") || len(m.views) > 0 || len(n.presentation.rows) > 0 {
		t.Fatalf("reset retained %d views and %d rows", len(m.views), len(n.presentation.rows))
	}
	load(120)
	v.Advance(time.Second)
	if !n.historyRowVisible(0) || m.scroll.Y() != 0 || len(calls) != 2 {
		t.Fatalf("new results did not start at top: %v, %v", m.visible.Get(), calls)
	}
}
