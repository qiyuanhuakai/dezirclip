package main

import (
	"context"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/internal/desktop/platform"
)

const nativePreviewHoverDelay = 300 * time.Millisecond

type nativeHoverPreview struct {
	row     protocol.DesktopEntry
	history uint64
	entered time.Time
	bounds  ui.Rect
	timer   *time.Timer
	ticket  uint64
	preview uint64
}

func (h *nativeHoverPreview) reset() {
	if h.timer != nil {
		h.timer.Stop()
	}
	*h = nativeHoverPreview{ticket: h.ticket + 1}
}

func (h *nativeHoverPreview) owns(p *Preview) bool {
	return p != nil && p.flyout.EntryID() != 0 && h.preview == p.flyout.Sequence()
}

func (n *nativeMain) hoverPreview(row protocol.DesktopEntry, generation uint64, bounds ui.Rect) {
	if !n.canHoverPreview() {
		return
	}
	h := &n.hover
	if h.row.Id == row.Id && h.history == generation && h.bounds == bounds {
		return
	}
	active := h.owns(n.preview)
	if active && n.preview.flyout.EntryID() != row.Id {
		if n.preview.window != nil {
			// Moving toward a flyout can cross other cards, especially
			// when the monitor edge puts it above or below its source.
			firstExit := h.row.Id == n.preview.flyout.EntryID()
			h.row, h.bounds, h.history = row, bounds, generation
			h.entered = time.Now()
			if firstExit || h.timer == nil {
				n.waitForHoverExit(n.session, h.ticket, 500*time.Millisecond)
			}
			return
		}
		n.closePreview()
		active = false
	}
	previous := h.preview
	h.reset()
	h.row, h.bounds, h.history = row, bounds, generation
	h.entered = time.Now()
	if active {
		h.preview = previous
	}
	n.scheduleHoveredRow()
}

func (n *nativeMain) scheduleHoveredRow() {
	h := &n.hover
	if h.row.Id == 0 || h.bounds.W <= 0 || h.bounds.H <= 0 || n.preview.flyout.EntryID() != 0 {
		return
	}
	delay := nativePreviewHoverDelay - time.Since(h.entered)
	if delay <= 0 {
		n.showHoveredRow()
		return
	}
	session, ticket := n.session, h.ticket
	h.timer = time.AfterFunc(delay, func() {
		n.update(session, func() {
			if h.ticket != ticket {
				return
			}
			h.timer = nil
			n.showHoveredRow()
		})
	})
}

func (n *nativeMain) canHoverPreview() bool {
	return n.session != nil && n.window != nil && n.preview != nil && !n.keyboard &&
		!n.history.Failed() && !n.mutating && !n.hasHistoryDialog() && !n.menuActive()
}

func (n *nativeMain) showHoveredRow() {
	h := &n.hover
	row := h.row
	if !n.canHoverPreview() || n.preview.flyout.EntryID() != 0 || row.Id == 0 || h.bounds.W <= 0 || h.bounds.H <= 0 ||
		!n.window.IsVisible() || n.history.Generation() != h.history {
		return
	}
	if !platform.WindowFocused(n.window) && (nativeConcealed(row) || !n.pinned && (n.shell == nil || !n.shell.passivePointer)) {
		return
	}
	n.showPreview(row, h.history, h.bounds)
	if n.preview.flyout.EntryID() == row.Id {
		h.preview = n.preview.flyout.Sequence()
	}
}

func (n *nativeMain) waitForHoverExit(session context.Context, ticket uint64, delay time.Duration) {
	h := &n.hover
	h.timer = time.AfterFunc(delay, func() {
		n.update(session, func() {
			if h.ticket != ticket || !h.owns(n.preview) {
				return
			}
			if w := n.preview.window; w != nil && previewPointerInside(w) {
				n.waitForHoverExit(session, ticket, 180*time.Millisecond)
				return
			}
			n.closePreview()
			h.timer = nil
			h.preview = 0
			// Count the time already spent over the next row during handoff.
			n.scheduleHoveredRow()
		})
	})
}
