package quickpaste

import (
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/quickpaste"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/internal/desktop/platform"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/patterns"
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
				window.Focus()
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
		p.pointerKnown = false
		window.SetContentBounds(bounds)
		window.Invalidate()
		p.scheduleRingTuck()
	}
}

func (p *Panel) layerRingInput(event ui.InputEvent, x, y float32) bool {
	// The compositor owns pointer coordinates. Keep the layer fixed during
	// the implicit grab so every event has the same surface-local origin.
	if event.Button != 0 {
		return false
	}
	switch event.Kind {
	case ui.InputPointerDown:
		p.ringPress = &[2]float32{event.X, event.Y}
		return true
	case ui.InputPointerUp:
		press := p.ringPress
		p.ringPress = nil
		if press == nil || event.Canceled {
			return true
		}
		dx, dy := event.X-press[0], event.Y-press[1]
		if dx*dx+dy*dy < 16 {
			return true
		}
		window, display := p.window, p.model.Display
		content := window.ContentBounds()
		area := mygo.Screen.DisplayMatching(content).WorkArea
		cursor := mygo.Point{
			X: content.X + int(x+event.X),
			Y: content.Y + int(y+event.Y),
		}
		mygo.RunOnMain(func() {
			if window == p.window && p.model.Visible && display == p.model.Display &&
				area.Width > 0 && area.Height > 0 {
				p.applyRingDrop(window, cursor, area, true)
			}
		})
		return true
	default:
		return false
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
		grip.HandleInput(func(event ui.InputEvent) bool { return p.layerRingInput(event, x, y) })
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
	if !p.model.Visible || p.model.PendingAction != "" || p.ringDock == "" {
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
		platform.RestoreLayerKeyboardFocus(p.window)
		p.window.SetContentBounds(bounds)
	}
	p.pointerKnown = false
	p.window.Invalidate()
}

func (p *Panel) drawRingEdgeToggle(c *ui.Context, size ui.Rect, tint ui.Color, tucked bool) {
	english, chinese := "Collapse quick paste", "收起快速粘贴"
	var x, y float32
	switch p.ringDock {
	case "top":
		x, y = (size.W-30)/2, 40
	case "left":
		x, y = 56, (size.H-22)/2
	case "right":
		x, y = size.W-86, (size.H-22)/2
	}
	arrow := map[string][2]string{"top": {"⌃", "⌄"}, "left": {"‹", "›"}, "right": {"›", "‹"}}[p.ringDock]
	glyph := arrow[0]
	if tucked {
		english, chinese = "Expand quick paste", "展开快速粘贴"
		glyph = arrow[1]
	}
	label := english
	if strings.HasPrefix(p.locale, "zh") {
		label = chinese
	}
	toggle := ui.ButtonBase(c.Key("ring-edge-toggle")).Label(label).Tooltip(label).
		Cursor(ui.CursorPointer).Radius(8).Background(tint.Alpha(.90)).Border(1, c.Theme().Text.Alpha(.15)).
		Center().Children(func() { ui.Text(c, glyph).FontSize(17).PassThrough() })
	if tucked {
		toggle.Fill()
	} else {
		toggle.Absolute().Left(x).Top(y).Size(30, 22)
	}
	if toggle.Clicked() || tucked && toggle.Hovered() {
		p.changeRingTuck(!tucked)
	}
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

func (p *Panel) ringRows(rows *quickpaste.View) []int {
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

func (p *Panel) moveRing(rows *quickpaste.View, delta int) {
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

func (p *Panel) drawRings(c *ui.Context, tint ui.Color, rows *quickpaste.View, pointerMoved bool) {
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
	categories := make([]patterns.RadialItem, 0, len(ringCategories))
	for _, kind := range ringCategories {
		selectCategory := func() {
			if p.ringKind != kind {
				p.chooseRingKind(kind)
				c.Invalidate()
			}
		}
		categories = append(categories, patterns.RadialItem{
			Key: kind, Label: p.word("kind_" + kind), CompactLabel: p.compactRingLabel(kind), Active: activeKind == kind,
			Select: selectCategory,
			Hover: func() {
				if pointerMoved {
					selectCategory()
				}
			},
		})
	}
	entries := make([]patterns.RadialItem, 0, len(indices))
	clicked := -1
	for _, index := range indices {
		row, _ := rows.Row(&p.model, index)
		entries = append(entries, patterns.RadialItem{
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
	patterns.RadialMenu(c, patterns.RadialMenuOptions{
		Dock: patterns.RadialDock(p.ringDock), Fill: tint,
		Inner: patterns.RadialBand{Items: categories, Slots: len(categories)},
		Outer: patterns.RadialBand{Items: entries, Slots: p.ringSlots},
	})
	if clicked >= 0 {
		p.model.Selected = clicked
		p.paste(rows)
	}
}

func (p *Panel) bindRingKeys(c *ui.Context, display string, rows *quickpaste.View) {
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
