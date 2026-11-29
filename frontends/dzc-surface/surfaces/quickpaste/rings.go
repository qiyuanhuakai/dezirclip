package quickpaste

import (
	"slices"
	"strconv"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/internal/desktop/platform"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/internal/model"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/uikit"
)

var ringCategories = []string{"text", "image", "file", "url", "code", "video", "rich_text"}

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
	if platform.NativeWayland() || !p.ringLayout || !p.model.Visible || p.stopping {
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
				!p.ringLayout || !p.model.Visible || display != p.model.Display {
				return
			}
			p.ringMove = nil
			if platform.PrimaryPointerDown() {
				p.scheduleRingDock(window)
				return
			}
			if p.ringDragBlur {
				p.ringDragBlur = false
				window.Focus()
			}
			cursor := mygo.Screen.CursorScreenPoint()
			area := mygo.Screen.DisplayNearestPoint(cursor).WorkArea
			if area.Width > 0 && area.Height > 0 {
				p.applyRingDrop(window, cursor, area, false)
			}
		})
	})
}

func (p *Panel) applyRingDrop(window *mygo.Window, cursor mygo.Point, area mygo.Rectangle, reposition bool) {
	bounds, dock := ringBounds(cursor, area)
	if reposition || dock != p.ringDock {
		p.ringDock = dock
		p.setRingSlots()
		p.pointerKnown = false
		window.SetContentBounds(bounds)
		window.Invalidate()
	}
}

func (p *Panel) trackLayerRingDrag(grip ui.Element, x, y float32) {
	// The compositor owns pointer coordinates. Keep the layer fixed during
	// the implicit grab so every event has the same surface-local origin.
	if dx, dy, moved := grip.Dragged(); moved {
		p.layerRingOffset.X += dx
		p.layerRingOffset.Y += dy
	}
	if grip.PressCanceled() {
		p.layerRingOffset = ui.Point{}
		return
	}
	if _, _, released := grip.DragEnded(); !released {
		return
	}
	offset := p.layerRingOffset
	p.layerRingOffset = ui.Point{}
	if offset == (ui.Point{}) {
		return
	}
	window := p.window
	content := window.ContentBounds()
	area := mygo.Screen.DisplayMatching(content).WorkArea
	if area.Width < 1 || area.Height < 1 {
		return
	}
	cursor := mygo.Point{
		X: content.X + int(x+ringGripWidth/2+offset.X),
		Y: content.Y + int(y+ringGripHeight/2+offset.Y),
	}
	p.applyRingDrop(window, cursor, area, true)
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

func (p *Panel) drawRingGrip(c *ui.Context, size ui.Rect, tint ui.Color) {
	if size.W <= 0 || size.H <= 0 {
		return
	}
	x, y := ringGripOrigin(size.W, size.H, p.ringDock)
	fill := tint
	fill.A = 190
	grip := ui.Box(c.Key("ring-move-grip")).Absolute().Left(x).Top(y).
		Size(ringGripWidth, ringGripHeight).Radius(12).Background(fill).
		Border(1, c.Theme().Text.Alpha(.15)).Cursor(ui.CursorMove)
	if platform.IsLayerShell(p.window) {
		p.trackLayerRingDrag(grip, x, y)
	} else {
		grip.DragWindow()
	}
	p.ringGripHovered = p.pointerKnown && p.pointerX >= x && p.pointerX < x+ringGripWidth &&
		p.pointerY >= y && p.pointerY < y+ringGripHeight
	grip.Children(func() {
		for row := range 2 {
			for col := range 3 {
				ui.Box(c.Key(row*3+col)).Absolute().Left(15+float32(col)*7).Top(11+float32(row)*7).
					Size(4, 4).Radius(2).Background(c.Theme().Text.Alpha(.64)).PassThrough()
			}
		}
	})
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

func ringCategory(kind string) string {
	switch kind {
	case "files":
		return "file"
	case "link":
		return "url"
	default:
		return kind
	}
}

func (p *Panel) ringRows(rows *model.View) []int {
	kind := p.ringKind
	limit := p.ringSlots
	indices := make([]int, 0, limit)
	for i := 0; i < rows.Len(&p.model) && len(indices) < limit; i++ {
		row, current := rows.Row(&p.model, i)
		if current && ringCategory(row.Kind) == kind {
			indices = append(indices, i)
		}
	}
	return indices
}

func (p *Panel) moveRing(rows *model.View, delta int) {
	indices := p.ringRows(rows)
	if len(indices) > 0 {
		index := slices.Index(indices, p.model.Selected)
		p.model.Selected = indices[min(len(indices)-1, max(0, index+delta))]
	}
}

func (p *Panel) chooseRingKind(kind string) {
	if p.ringKind != kind {
		p.ringKind = kind
		p.model.Selected = -1
	}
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

func (p *Panel) drawRings(c *ui.Context, kit uikit.Kit, tint ui.Color, rows *model.View, pointerMoved bool) {
	if p.ringKind == "" {
		for i := range rows.Len(&p.model) {
			row, ok := rows.Row(&p.model, i)
			if kind := ringCategory(row.Kind); ok && slices.Contains(ringCategories, kind) {
				p.ringKind = kind
				break
			}
		}
	}
	activeKind := p.ringKind
	if activeKind == "" {
		activeKind = ringCategories[0]
	}
	indices := p.ringRows(rows)
	if !slices.Contains(indices, p.model.Selected) {
		p.model.Selected = -1
		if len(indices) != 0 {
			p.model.Selected = indices[0]
		}
	}
	categories := make([]uikit.QuickPasteRingItem, 0, len(ringCategories))
	for _, kind := range ringCategories {
		categories = append(categories, uikit.QuickPasteRingItem{
			Key: kind, Label: p.word("kind_" + kind), CompactLabel: p.compactRingLabel(kind), Active: activeKind == kind,
			Hover: func() {
				if pointerMoved && p.ringKind != kind {
					p.chooseRingKind(kind)
					c.Invalidate()
				}
			},
		})
	}
	entries := make([]uikit.QuickPasteRingItem, 0, len(indices))
	clicked := -1
	for _, index := range indices {
		row, _ := rows.Row(&p.model, index)
		entries = append(entries, uikit.QuickPasteRingItem{
			Key: strconv.FormatInt(row.ID, 10), Label: row.Text, Detail: row.SourceApp, Active: p.model.Selected == index,
			Select: func() {
				if p.model.CanSelect() {
					clicked = index
				}
			},
			Hover: func() {
				if p.model.CanSelect() && pointerMoved && p.model.Selected != index {
					p.model.Selected = index
					c.Invalidate()
				}
			},
		})
	}
	kit.QuickPasteRings(c, p.ringDock, p.ringSlots, tint, categories, entries)
	if clicked >= 0 {
		p.model.Selected = clicked
		p.paste(rows)
	}
}

func (p *Panel) bindRingKeys(c *ui.Context, display string, rows *model.View) {
	for key, action := range map[ui.Key]func(){
		ui.KeyEscape: func() { p.dismiss("cancel") },
		ui.KeyEnter:  func() { p.paste(rows) },
		ui.KeyDown:   func() { p.moveRing(rows, 1) },
		ui.KeyUp:     func() { p.moveRing(rows, -1) },
		ui.KeyLeft:   func() { p.shiftRingKind(-1) },
		ui.KeyRight:  func() { p.shiftRingKind(1) },
	} {
		c.OnShortcut(0, key, func() {
			if p.model.Display == display {
				action()
				c.Invalidate()
			}
		})
	}
}

func (p *Panel) shiftRingKind(delta int) {
	count := len(ringCategories)
	index := max(0, slices.Index(ringCategories, p.ringKind))
	p.chooseRingKind(ringCategories[(index+delta+count)%count])
}
