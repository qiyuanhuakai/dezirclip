package quickpaste

import (
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/internal/desktop/platform"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/patterns"
)

type ringGeometry struct {
	dock   string
	slots  int
	tucked bool
}

func (p *Panel) syncRingGeometry() {
	p.ensureView()
	p.ringGeometry.Set(ringGeometry{p.ringDock, p.ringSlots, p.ringExpanded != nil})
}

func (p *Panel) drawRing(background style.Color, display string) {
	menu := p.ensureRing()
	layer := ui.Box().Style(style.Width(style.Fill), style.Height(style.Fill)).
		OnHover(func(over bool) {
			if p.window == nil || p.model.Display != display {
				return
			}
			p.pointerKnown = over
			if over {
				p.cancelRingTuck()
			} else {
				p.scheduleRingTuck()
			}
		})
	p.bindRingInput(layer)
	size := layer.Size()
	layer.Children(func() {
		ui.Dynamic(func() {
			geometry := p.ringGeometry.Get()
			if geometry.tucked {
				p.drawRingEdgeToggle(size, background, geometry.dock, true)
				return
			}
			menu.draw(patterns.RadialDock(geometry.dock), geometry.slots, background, func(kind string) string {
				return p.word("kind_" + kind)
			}, p.compactRingLabel)
			p.drawRingGrip(size, background, geometry.dock)
			if geometry.dock != "" {
				p.drawRingEdgeToggle(size, background, geometry.dock, false)
			}
		})
	})
	for key, action := range map[ui.Key]func(){
		ui.KeyEscape: func() { p.dismiss("cancel") },
		ui.KeyEnter:  menu.activate,
		ui.KeyDown:   func() { menu.move(1) },
		ui.KeyUp:     func() { menu.move(-1) },
		ui.KeyLeft:   func() { menu.shiftKind(-1) },
		ui.KeyRight:  func() { menu.shiftKind(1) },
	} {
		ui.Shortcut(0, key, func() {
			if p.model.Display == display && (key == ui.KeyEscape || p.ringExpanded == nil) {
				action()
			}
		})
	}
}

func (p *Panel) drawRingGrip(size ui.Reader[ui.Size], tint style.Color, dock string) {
	fill := tint
	fill.A = 190
	grip := ui.Box().Style(
		style.Position(style.Absolute), style.Width(ringGripWidth), style.Height(ringGripHeight),
		style.Radius(12), style.Background(fill), style.BorderWidth(1),
		style.BorderColor(style.Palette.Text.Alpha(.15)), style.Cursor(style.CursorMove),
		style.Dynamic(func() style.Attr {
			bounds := size.Get()
			x, y := ringGripOrigin(bounds.Width, bounds.Height, dock)
			return style.Of(style.Left(x), style.Top(y))
		}),
	).OnHover(func(over bool) { p.ringGripHovered = over })
	if p.window != nil && platform.IsLayerShell(p.window) {
		grip.OnPointer(p.layerRingInput)
	} else {
		grip.DragWindow()
	}
	grip.Children(func() {
		for row := range 2 {
			for col := range 3 {
				ui.Box().Style(
					style.Position(style.Absolute), style.Left(15+float32(col)*7), style.Top(11+float32(row)*7),
					style.Width(4), style.Height(4), style.Radius(2), style.Background(style.Palette.Text.Alpha(.64)),
				).PassThrough(true)
			}
		}
	})
}

func (p *Panel) drawRingEdgeToggle(size ui.Reader[ui.Size], tint style.Color, dock string, tucked bool) {
	english, chinese := "Collapse quick paste", "收起快速粘贴"
	arrow := map[string][2]string{"top": {"⌃", "⌄"}, "left": {"‹", "›"}, "right": {"›", "‹"}}[dock]
	glyph := arrow[0]
	if tucked {
		english, chinese = "Expand quick paste", "展开快速粘贴"
		glyph = arrow[1]
	}
	label := english
	if strings.HasPrefix(p.locale, "zh") {
		label = chinese
	}
	toggle := ui.ButtonBase().Label(label).Tooltip(label).Style(
		style.Cursor(style.CursorPointer), style.Radius(8), style.Background(tint.Alpha(.90)),
		style.BorderWidth(1), style.BorderColor(style.Palette.Text.Alpha(.15)),
		style.Align(style.Center), style.Justify(style.Center),
	).OnClick(func() { p.changeRingTuck(!tucked) })
	if tucked {
		toggle.Style(style.Width(style.Fill), style.Height(style.Fill)).OnHover(func(over bool) {
			if over {
				p.changeRingTuck(false)
			}
		})
	} else {
		toggle.Style(style.Position(style.Absolute), style.Width(30), style.Height(22), style.Dynamic(func() style.Attr {
			bounds := size.Get()
			x, y := (bounds.Width-30)/2, float32(40)
			switch dock {
			case "left":
				x, y = 56, (bounds.Height-22)/2
			case "right":
				x, y = bounds.Width-86, (bounds.Height-22)/2
			}
			return style.Of(style.Left(x), style.Top(y))
		}))
	}
	toggle.Children(func() { ui.Text(glyph).Style(style.FontSize(17)).PassThrough(true) })
}
