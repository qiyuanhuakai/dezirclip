package main

import (
	"context"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/patterns"
)

type nativePinSource struct {
	id         int64
	generation uint64
}

func (n *nativeMain) canReorderVisiblePins() bool {
	sort := n.history.Filter().Sort
	if n.session == nil || sort != "" && sort != "pinned" {
		return false
	}
	count := 0
	for i := 0; i < n.history.Count(); i++ {
		row := n.history.Row(i)
		if !row.IsPinned {
			break
		}
		if row.Id > 0 {
			count++
			if count == 2 {
				return true
			}
		}
	}
	return false
}

func (n *nativeMain) pinReorderGrip(row protocol.DesktopEntry, index int, generation uint64, enabled bool, onDrag func()) *patterns.ItemCardReorder {
	if !enabled || row.Id <= 0 || !row.IsPinned {
		return nil
	}
	source := nativePinSource{row.Id, generation}
	focus := n.pinFocus.id == row.Id && n.pinFocus.generation != generation && !n.mutating
	if focus {
		n.pinFocus = nativePinSource{}
	}
	return &patterns.ItemCardReorder{
		Label: n.text("native_pin_reorder"),
		Value: source, Disabled: n.mutating || n.history.Failed(), Focus: focus,
		OnDrag: onDrag,
		OnMove: func(earlier bool) {
			step := 1
			if earlier {
				step = -1
			}
			for next := index + step; next >= 0 && next < n.history.Count(); next += step {
				anchor := n.history.Row(next)
				if !anchor.IsPinned {
					break
				}
				if anchor.Id > 0 {
					n.movePinnedRow(source, anchor.Id, earlier, true)
					break
				}
			}
		},
	}
}

func (n *nativeMain) pinDropTarget(c *ui.Context, card ui.Element, row protocol.DesktopEntry, generation uint64) {
	type dropMarker struct {
		visible, before bool
	}
	marker := ui.NewSignal(dropMarker{})
	valid := func(source nativePinSource) bool {
		return !n.mutating && !n.history.Failed() && source.id != row.Id &&
			source.generation == generation && generation == n.history.Generation()
	}
	before := func(at ui.Point) bool {
		bounds := card.Bounds()
		return at.Y < bounds.Y+bounds.H/2
	}
	card.OnDragMove(func(source nativePinSource, at ui.Point) {
		marker.Set(dropMarker{valid(source), before(at)})
	}).OnDragOver(func(_ nativePinSource, over bool) {
		if !over {
			marker.Set(dropMarker{})
		}
	}).OnDrop(func(source nativePinSource, at ui.Point) {
		marker.Set(dropMarker{})
		if valid(source) {
			n.movePinnedRow(source, row.Id, before(at), false)
			n.syncNativeView()
		}
	})
	ui.Watch(marker.Get, func(_, _ dropMarker) { card.Repaint() })
	accent := c.Theme().Accent
	card.DrawOver(func(p *ui.Painter, r ui.Rect) {
		state := marker.Peek()
		if state.visible {
			top := r.Y
			if !state.before {
				top += r.H - 2
			}
			p.Fill(ui.Rect{X: r.X + 5, Y: top, W: max(0, r.W-10), H: 2}, accent, 1)
		}
	})
}

func (n *nativeMain) movePinnedRow(source nativePinSource, anchor int64, before, keyboard bool) {
	if n.session == nil || n.history.State().ServiceInstanceId == "" || n.mutating || n.history.Failed() ||
		source.generation != n.history.Generation() || source.id == anchor {
		return
	}
	if keyboard {
		n.pinFocus = source
	}
	n.mutating, n.notice = true, ""
	n.hover.reset()
	n.closePreview()
	session, state := n.session, n.history.State()
	go func() {
		ctx, cancel := context.WithTimeout(session, 5*time.Second)
		defer cancel()
		err := n.library.movePin(ctx, state, protocol.LibraryPinMove{Id: source.id, AnchorId: anchor, Before: before})
		n.update(session, func() {
			n.mutating = false
			if err != nil {
				n.pinFocus = nativePinSource{}
				n.notice = n.text("native_pin_reorder_failed")
			}
		})
	}()
}
