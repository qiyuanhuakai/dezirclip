package quickpaste

import (
	"math"
	"slices"
	"strconv"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/internal/desktop/platform"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/controls"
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
				p.drawRingTab(background, geometry.dock)
				return
			}
			menu.draw(patterns.RadialDock(geometry.dock), geometry.slots, background, func(kind string) string {
				return p.word("kind_" + kind)
			}, p.compactRingLabel)
			ui.Dynamic(func() {
				bounds := size.Get()
				shape := ringInput{width: int(bounds.Width + .5), height: int(bounds.Height + .5), slots: geometry.slots, dock: geometry.dock, single: p.singleRing}
				cx, cy, r, hub := shape.geometry()
				if r < 1 || hub < 1 {
					return
				}
				menu.drawRanks(geometry, cx, cy, r)
				p.drawRingHub(menu, background, geometry.dock, float32(cx), float32(cy), float32(hub))
			})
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

func absolute(x, y, w, h float32) style.Attr {
	return style.Of(style.Position(style.Absolute), style.Left(x), style.Top(y), style.Width(w), style.Height(h))
}

// The outer band uses the same midpoints as Deziro UI's radial sectors.
// Ranks never take pointer events away from the corresponding sector.
func (m *ringMenu) drawRanks(g ringGeometry, cx, cy, r float64) {
	start, span, offset, direction := ringAngles(g.dock)
	ui.Dynamic(func() {
		rows, kind := m.view.Get(), m.kind.Get()
		for rank, index := range m.indices(rows, kind) {
			angle := start + span*(float64(rank)+offset)/float64(g.slots)
			x, y := float32(cx+direction*.845*r*math.Cos(angle)), float32(cy+.845*r*math.Sin(angle))
			width := float32(17)
			if rank >= 9 {
				width = 21
			}
			ui.Box().Style(absolute(x-width/2, y-29, width, 15), style.Radius(8),
				style.Align(style.Center), style.Justify(style.Center), style.Background(func() style.Color {
					if m.selected.Get() == index {
						return style.Palette.AccentText.Alpha(.2)
					}
					return style.Palette.Text.Alpha(.09)
				})).PassThrough(true).Children(func() {
				ui.Text(strconv.Itoa(rank+1)).Style(style.FontSize(10), style.FontWeight(style.Bold), style.TextColor(func() style.Color {
					if m.selected.Get() == index {
						return style.Palette.AccentText
					}
					return style.Palette.Text
				})).PassThrough(true)
			})
		}
	})
}

func (p *Panel) drawRingHub(m *ringMenu, fill style.Color, dock string, x, y, r float32) {
	// Clip the same disc at the screen edge for all three half-ring docks.
	t := ui.Current().Theme()
	grip := ui.Box().Label(p.word("ring_drag")).Style(absolute(x-r, y-r, 2*r, 2*r), style.Radius(r), style.Background(fill),
		style.BorderWidth(1), style.BorderColor(t.Text.Alpha(.10)), style.Cursor(style.CursorMove),
		style.Hover(style.BorderColor(t.Accent.Alpha(.65)))).
		HitTest(func(px, py float32, b ui.Rect) bool { dx, dy := px-b.X-r, py-b.Y-r; return dx*dx+dy*dy < r*r }).
		OnHover(func(over bool) { p.ringGripHovered = over })
	if p.window != nil && platform.IsLayerShell(p.window) {
		grip.OnPointer(p.layerRingInput)
	} else {
		grip.DragWindow()
	}
	grip.Children(func() {
		if m.single {
			p.drawRingPreview(m, r, dock)
		} else if dock == "" {
			ui.Dynamic(func() {
				indices := m.indices(m.view.Get(), m.kind.Get())
				caption := p.word("empty")
				if n := len(indices); n > 0 {
					caption = strconv.Itoa(slices.Index(indices, m.selected.Get())+1) + " / " + strconv.Itoa(n)
				} else if status := p.visual.status.Get(); status.loading {
					caption = "…"
				} else if status.err != "" {
					caption = p.word("ring_error")
				}
				ui.Column().Style(absolute(0, 0, 2*r, 2*r), style.Align(style.Center), style.Justify(style.Center), style.Gap(2)).PassThrough(true).Children(func() {
					if len(indices) > 0 {
						ui.Row().Style(style.Align(style.Center), style.Gap(3)).PassThrough(true).Children(func() {
							controls.MetadataIcon(m.kind.Get())
							ui.Text(p.word("kind_"+m.kind.Get())).Style(style.TextColor(t.TextMuted), style.FontSize(11)).PassThrough(true)
						})
					}
					font := float32(18)
					if len(indices) == 0 {
						font = 11
					}
					ui.Text(caption).Style(style.FontSize(font), style.FontWeight(style.Bold), style.TextColor(t.Text)).PassThrough(true)
				})
			})
		}
		if dock == "" {
			ui.Box().Style(absolute(r-12, 2*r-17, 24, 4), style.Radius(2), style.Background(t.Text.Alpha(.29))).PassThrough(true)
		}
	})
	if dock != "" {
		// A single inset control replaces the two overlapping floating boxes.
		bx, by := x-15, y+6
		if dock == "left" {
			bx, by = x+6, y-15
		}
		if dock == "right" {
			bx, by = x-36, y-15
		}
		ui.ButtonBase().Style(absolute(bx, by, 30, 30), style.Radius(15),
			style.Cursor(style.CursorPointer), style.Background(t.Text.Alpha(.08)), style.Hover(style.Background(t.Accent.Alpha(.22)))).
			Label(p.word("ring_tuck")).KeepFocus().OnClick(func() { p.changeRingTuck(true) }).
			Draw(chevron(dock, false, t.Text))
	}
}

func chevron(dock string, expand bool, color style.Color) func(*ui.Painter, ui.Rect) {
	return func(p *ui.Painter, b ui.Rect) {
		x, y := b.X+b.W/2, b.Y+b.H/2
		d := float32(1)
		if dock == "right" {
			d = -1
		}
		if expand {
			d = -d
		}
		var path ui.Path
		if dock == "top" {
			path.MoveTo(x-4, y+d*2)
			path.LineTo(x, y-d*2)
			path.LineTo(x+4, y+d*2)
		} else {
			path.MoveTo(x+d*2, y-4)
			path.LineTo(x-d*2, y)
			path.LineTo(x+d*2, y+4)
		}
		p.StrokePath(&path, 1.7, color)
	}
}

func (p *Panel) drawRingTab(tint style.Color, dock string) {
	t := ui.Current().Theme()
	ui.ButtonBase().Label(p.word("ring_expand")).KeepFocus().Style(style.Cursor(style.CursorPointer),
		style.Width(style.Fill), style.Height(style.Fill), style.Radius(ringTabThickness/2),
		style.Background(tint.Mix(t.Accent, .12)), style.BorderWidth(1), style.BorderColor(t.Accent.Alpha(.32))).
		OnClick(func() { p.changeRingTuck(false) }).OnHover(func(over bool) {
		if over {
			p.changeRingTuck(false)
		}
	}).
		Draw(chevron(dock, true, t.Text))
}
