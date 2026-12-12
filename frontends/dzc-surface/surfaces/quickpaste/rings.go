package quickpaste

import (
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/internal/desktop/platform"
)

func (p *Panel) placeDesktopRing() {
	cursor := mygo.Screen.CursorScreenPoint()
	display := mygo.Screen.DisplayNearestPoint(cursor)
	area := display.WorkArea
	if area.Width < 1 || area.Height < 1 {
		p.window.SetContentSize(440, 440)
		p.local.placeAtCursor(p.window)
		return
	}
	bounds, dock := ringBounds(cursor, area)
	p.ringDock = dock
	p.window.SetContentBounds(bounds)
}

func (p *Panel) setRingSlots() {
	value := p.ringFullSlots
	if p.ringDock != "" {
		value = p.ringHalfSlots
	}
	p.ringSlots = ringSlots(value, p.ringDock)
}

// Some window managers take focus while a native move owns the mouse.
func (p *Panel) keepRingDuringDrag(window *mygo.Window) bool {
	if platform.NativeWayland() || !p.ringLayout || !p.model.Visible || !p.ringGripHovered || !platform.PrimaryPointerDown() {
		return false
	}
	p.ringDragBlur = true
	p.scheduleRingDock(window)
	return true
}

// A native window move may emit several offsets before its final position.
// Wait for the window to settle, then change geometry only when the dock changes.
func (p *Panel) scheduleRingDock(window *mygo.Window) {
	if platform.NativeWayland() || !p.ringLayout || !p.model.Visible || p.stopping || p.ringExpanded != nil {
		return
	}
	if p.ringMove != nil {
		p.ringMove.Stop()
	}
	p.ringMoveEpoch++
	epoch, display := p.ringMoveEpoch, p.model.Display
	p.ringMove = time.AfterFunc(180*time.Millisecond, func() {
		mygo.RunOnMain(func() {
			if epoch != p.ringMoveEpoch || window != p.window || p.stopping ||
				!p.ringLayout || !p.model.Visible || display != p.model.Display || p.ringExpanded != nil {
				return
			}
			p.ringMove = nil
			if platform.PrimaryPointerDown() {
				p.scheduleRingDock(window)
				return
			}
			if p.ringDragBlur {
				p.ringDragBlur = false
				if !p.passivePointer {
					window.Focus()
				}
			}
			bounds := window.ContentBounds()
			x, y := ringGripOrigin(float32(bounds.Width), float32(bounds.Height), p.ringDock)
			// Native movement ends at release even when the pointer moves on.
			grip := mygo.Point{X: bounds.X + int(x+ringGripWidth/2), Y: bounds.Y + int(y+ringGripHeight/2)}
			area := mygo.Screen.DisplayNearestPoint(grip).WorkArea
			if area.Width > 0 && area.Height > 0 {
				p.applyRingDrop(window, grip, area, false)
			}
		})
	})
}

func (p *Panel) applyRingDrop(window *mygo.Window, cursor mygo.Point, area mygo.Rectangle, reposition bool) {
	bounds, dock := ringBounds(cursor, area)
	if reposition || dock != p.ringDock {
		p.ringDock = dock
		p.setRingSlots()
		p.syncRows()
		p.pointerKnown = false
		window.SetContentBounds(bounds)
		p.syncRingGeometry()
		p.scheduleRingTuck()
	}
}

func (p *Panel) layerRingInput(event ui.PointerEvent) {
	if event.Button != 0 {
		return
	}
	// The compositor owns pointer coordinates. Keep the layer fixed during
	// the implicit grab so every event has the same surface-local origin.
	switch event.Kind {
	case ui.PointerPress:
		p.ringPress = &[2]float32{event.X, event.Y}
	case ui.PointerCancel:
		p.ringPress = nil
	case ui.PointerRelease:
		press := p.ringPress
		p.ringPress = nil
		if press == nil {
			return
		}
		dx, dy := event.X-press[0], event.Y-press[1]
		if dx*dx+dy*dy < 16 {
			return
		}
		window, display := p.window, p.model.Display
		content := window.ContentBounds()
		area := mygo.Screen.DisplayMatching(content).WorkArea
		cursor := mygo.Point{X: content.X + int(event.Window.X), Y: content.Y + int(event.Window.Y)}
		mygo.RunOnMain(func() {
			if window == p.window && p.model.Visible && display == p.model.Display &&
				area.Width > 0 && area.Height > 0 {
				p.applyRingDrop(window, cursor, area, true)
			}
		})
	}
}

const ringGripWidth, ringGripHeight = float32(48), float32(32)

func ringGripOrigin(width, height float32, dock string) (float32, float32) {
	x, y := (width-ringGripWidth)/2, (height-ringGripHeight)/2
	switch dock {
	case "left":
		x = 5
	case "right":
		x = width - ringGripWidth - 5
	case "top":
		y = 5
	}
	return x, y
}

const ringTabThickness, ringTabLength = 24, 76

func (p *Panel) cancelRingTuck() {
	if p.ringLeave != nil {
		p.ringLeave.Stop()
		p.ringLeave = nil
	}
}

func (p *Panel) scheduleRingTuck() {
	p.cancelRingTuck()
	if p.ringDock == "" || p.ringExpanded != nil {
		return
	}
	window, display := p.window, p.model.Display
	var timer *time.Timer
	timer = time.AfterFunc(300*time.Millisecond, func() {
		mygo.RunOnMain(func() {
			if p.ringLeave != timer {
				return
			}
			p.ringLeave = nil
			if p.window != window || p.model.Display != display || p.pointerKnown || p.ringPress != nil ||
				p.ringMove != nil || platform.PrimaryPointerDown() ||
				(platform.IsLayerShell(window) && platform.PointerOnWaylandSurface(window)) {
				return
			}
			p.changeRingTuck(true)
		})
	})
	p.ringLeave = timer
}

func tuckedRingBounds(bounds mygo.Rectangle, dock string) mygo.Rectangle {
	width, height := ringTabThickness, ringTabLength
	if dock == "top" {
		width, height = ringTabLength, ringTabThickness
	}
	width, height = min(bounds.Width, width), min(bounds.Height, height)
	switch dock {
	case "top":
		bounds.X += (bounds.Width - width) / 2
	case "left", "right":
		bounds.Y += (bounds.Height - height) / 2
		if dock == "right" {
			bounds.X += bounds.Width - width
		}
	}
	bounds.Width, bounds.Height = width, height
	return bounds
}

func (p *Panel) changeRingTuck(tucked bool) {
	if p.window == nil || !p.model.Visible || p.model.PendingAction != "" || p.ringDock == "" || tucked == (p.ringExpanded != nil) {
		return
	}
	p.cancelRingTuck()
	if tucked && p.ringExpanded == nil {
		bounds := p.window.ContentBounds()
		p.ringExpanded = &bounds
		tab := tuckedRingBounds(bounds, p.ringDock)
		if platform.IsLayerShell(p.window) {
			window, expanded := p.window, p.ringExpanded
			window.Update(func() {
				if p.window == window && p.ringExpanded == expanded && p.model.Visible {
					platform.RemapLayerTab(window, tab)
				}
			})
		} else {
			p.window.SetContentBounds(tab)
		}
	} else if !tucked && p.ringExpanded != nil {
		bounds := *p.ringExpanded
		p.ringExpanded = nil
		if !p.passivePointer {
			platform.RestoreLayerKeyboardFocus(p.window)
		}
		p.window.SetContentBounds(bounds)
	}
	p.pointerKnown = false
	p.syncRows()
	p.syncRingGeometry()
}

func ringBounds(cursor mygo.Point, area mygo.Rectangle) (mygo.Rectangle, string) {
	width, height := min(440, area.Width), min(440, area.Height)
	dock := ""
	left, right, top := cursor.X-area.X, area.X+area.Width-cursor.X, cursor.Y-area.Y
	if nearest := min(left, right, top); nearest <= 48 {
		switch nearest {
		case top:
			dock, height = "top", min(224, height)
		case left:
			dock, width = "left", min(224, width)
		default:
			dock, width = "right", min(224, width)
		}
	}
	x := min(max(cursor.X-width/2, area.X), area.X+area.Width-width)
	y := min(max(cursor.Y-height/2, area.Y), area.Y+area.Height-height)
	return mygo.Rectangle{X: x, Y: y, Width: width, Height: height}, dock
}

func (p *Panel) compactRingLabel(kind string) string {
	if p.locale == "en" {
		switch kind {
		case "image":
			return "Img"
		case "video":
			return "Vid"
		case "rich_text":
			return "Rich"
		}
	}
	if kind == "rich_text" {
		return "富文"
	}
	return p.word("kind_" + kind)
}

func ringSlots(value *int64, dock string) int {
	fallback, limit := 8, 12
	if dock != "" {
		fallback, limit = 5, 8
	}
	if value != nil && *value >= 3 && *value <= int64(limit) {
		return int(*value)
	}
	return fallback
}
