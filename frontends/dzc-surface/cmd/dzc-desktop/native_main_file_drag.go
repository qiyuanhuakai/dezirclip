package main

import (
	"context"

	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/filetransfer"
)

type nativeFileGesture struct {
	id     int64
	start  ui.Point
	cancel context.CancelFunc
	armed  bool
	spent  bool
}

func (g *nativeFileGesture) takeClick(id int64) bool {
	if id == g.id && g.spent {
		g.spent = false
		return true
	}
	return false
}

func nativeFileCard(row protocol.DesktopEntry) bool {
	return filetransfer.Draggable(row)
}

func (n *nativeMain) fileCardPointer(event ui.PointerEvent, row protocol.DesktopEntry, generation uint64) {
	if event.Button != 0 {
		return
	}
	g := &n.fileGesture
	switch event.Kind {
	case ui.PointerPress:
		if g.cancel != nil {
			g.cancel()
		}
		*g = nativeFileGesture{id: row.Id, start: ui.Point{X: event.X, Y: event.Y}, armed: true}
	case ui.PointerMove:
		if g.id != row.Id || !g.armed {
			return
		}
		dx, dy := event.X-g.start.X, event.Y-g.start.Y
		if dx*dx+dy*dy >= 36 {
			g.armed, g.spent = false, true
			n.dragHistoryFiles(row, generation)
		}
	case ui.PointerRelease, ui.PointerCancel:
		if g.id == row.Id {
			g.armed = false
			if g.cancel != nil {
				g.cancel()
			}
		}
	}
}

func (n *nativeMain) dragHistoryFiles(row protocol.DesktopEntry, generation uint64) {
	if n.session == nil || n.window == nil {
		return
	}
	view := func() filetransfer.DragView {
		concealed := nativeConcealed(row)
		return filetransfer.DragView{State: n.history.State(), Generation: n.history.Generation(), Busy: n.mutating, Failed: n.history.Failed(),
			Concealed: concealed, CanReveal: concealed && n.canUseProtectedRow(row)}
	}
	request, ok := filetransfer.PrepareDrag(row, generation, view())
	if !ok {
		return
	}
	n.mutating, n.notice = true, ""
	n.hover.reset()
	n.closePreview()
	session, window := n.session, n.window
	drag, cancel := context.WithCancel(session)
	n.fileGesture.cancel = cancel
	n.presentation.fileDragActive.Set(true)
	n.shell.dock.dialogs.Add(1)
	// GTK delivers Escape to the X11 drag source. Ordinary file clicks
	// stay passive until motion has crossed the drag threshold.
	if n.shell.passivePointer && !n.shell.passiveReveal {
		window.Focus()
	}
	go func() {
		defer cancel()
		err := request.Run(drag, func(ctx context.Context, params protocol.FileDragParams) error {
			return n.library.dragFiles(ctx, window, params, func() bool { return n.session == session && request.Current(view()) })
		})
		n.shell.dock.dialogs.Add(-1)
		n.update(session, func() {
			n.mutating = false
			n.fileGesture.cancel = nil
			n.presentation.fileDragActive.Set(false)
			if request.NotifyFailure(view(), err) {
				n.notice = n.text("native_file_drag_failed")
			}
		})
	}()
}

func (n *nativeMain) cancelNativeFileDrag() {
	if cancel := n.fileGesture.cancel; cancel != nil {
		cancel()
		if n.window != nil {
			n.window.CancelDataDrag()
		}
		if n.presentation != nil {
			n.presentation.fileDragActive.Set(false)
		}
	}
}
