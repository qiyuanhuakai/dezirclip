package windowappearance

import (
	"math"
	"runtime"
	"slices"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/skinlayout"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/internal/desktop/platform"
)

// A window silhouette is compiled once for both the compositor input region
// and the visual clip. A material may paint inside it, never beyond it.
type silhouette struct {
	points []ui.Point
	path   *ui.Path
	rect   ui.Rect
}

func newSilhouette(shape *skinlayout.Shape) *silhouette {
	if shape == nil || shape.Kind != "path" || len(shape.Commands) < 4 || len(shape.Commands) > 256 {
		return nil
	}
	poly := &silhouette{}
	var last ui.Point
	for i, op := range shape.Commands {
		if len(op) == 0 {
			return nil
		}
		kind, _ := op[0].(string)
		count, valid := map[string]int{"M": 1, "L": 1, "Q": 2, "C": 3, "Z": 0}[kind]
		if !valid || len(op) != 1+2*count || (i == 0) != (kind == "M") || (kind == "Z") != (i+1 == len(shape.Commands)) {
			return nil
		}
		var points [4]ui.Point
		points[0] = last
		for k := 1; k <= count; k++ {
			x, xok := op[2*k-1].(float64)
			y, yok := op[2*k].(float64)
			if !xok || !yok || x < 0 || x > 1 || y < 0 || y > 1 {
				return nil
			}
			points[k] = ui.Point{X: float32(x), Y: float32(y)}
		}
		if kind == "Z" {
			poly.points = append(poly.points, poly.points[0])
			break
		}
		if count == 1 {
			poly.points = append(poly.points, points[1])
		} else {
			// Evaluate a normalized Bézier polygon once. Work per frame
			// is independent of the authoring language.
			for j := 1; j <= 16; j++ {
				t := float32(j) / 16
				q := points
				for depth := count; depth > 0; depth-- {
					for n := 0; n < depth; n++ {
						q[n].X += (q[n+1].X - q[n].X) * t
						q[n].Y += (q[n+1].Y - q[n].Y) * t
					}
				}
				poly.points = append(poly.points, q[0])
			}
		}
		last = points[count]
	}
	return poly
}

func (s *silhouette) scaled(box ui.Rect) *ui.Path {
	if s.path != nil && s.rect == box {
		return s.path
	}
	out := new(ui.Path).FillRule(ui.EvenOdd)
	for index, point := range s.points {
		x, y := box.X+point.X*box.W, box.Y+point.Y*box.H
		if index == 0 {
			out.MoveTo(x, y)
		} else {
			out.LineTo(x, y)
		}
	}
	s.path, s.rect = out.Close(), box
	return s.path
}

func (*silhouette) EffectMargin() ui.Point { return ui.Point{} }
func (s *silhouette) PaintEffect(p *ui.Painter, box ui.Rect, content *ui.Bitmap, inset ui.Point) {
	p.ClipPath(s.scaled(box), func() {
		source := ui.Rect{X: inset.X, Y: inset.Y, W: box.W * p.Scale(), H: box.H * p.Scale()}
		p.ImageRegion(content, source, box)
	})
}

// Each scanline uses half-open crossings. Adjacent equal spans coalesce.
// Use a bounded region even if a compositor reports an implausible size.
func outlineRegion(poly *silhouette, bounds ui.Size, radius float32) []mygo.Rectangle {
	w, h := int(bounds.Width+.5), int(bounds.Height+.5)
	if w <= 0 || h <= 0 || w > 8192 || h > 8192 {
		return nil
	}
	radius = min(radius, float32(min(w, h))/2)
	if poly == nil && radius <= 0 {
		return nil
	}
	var runs []mygo.Rectangle
	appendRun := func(y, x0, x1 int) {
		if x1 <= x0 {
			return
		}
		if len(runs) > 0 {
			prev := &runs[len(runs)-1]
			if prev.X == x0 && prev.Width == x1-x0 && prev.Y+prev.Height == y {
				prev.Height++
				return
			}
		}
		runs = append(runs, mygo.Rectangle{X: x0, Y: y, Width: x1 - x0, Height: 1})
	}
	if poly == nil {
		for y := 0; y < h; y++ {
			d := float64(max(0, radius-float32(min(y, h-1-y))-.5))
			inset := int(math.Round(float64(radius) - math.Sqrt(float64(radius*radius)-d*d)))
			appendRun(y, inset, w-inset)
		}
		return runs
	}
	var hits []int
	for y := 0; y < h; y++ {
		row := (float32(y) + .5) / float32(h)
		hits = hits[:0]
		for i := 1; i < len(poly.points); i++ {
			a, b := poly.points[i-1], poly.points[i]
			if (a.Y <= row) == (b.Y <= row) {
				continue
			}
			x := a.X + (row-a.Y)/(b.Y-a.Y)*(b.X-a.X)
			hits = append(hits, int(x*float32(w)+.5))
		}
		slices.Sort(hits)
		for i := 1; i < len(hits); i += 2 {
			appendRun(y, hits[i-1], hits[i])
			if len(runs) > 16384 {
				return nil
			}
		}
	}
	return runs
}

// PadContent reserves the Rust validator's protected inner rectangle.
// Attach it to the painted child so the outer band still has a fill.
func PadContent(content ui.Element, shape *skinlayout.Shape, minimum float32) {
	if shape == nil || shape.Kind != "path" {
		return
	}
	size := content.Size()
	content.Style(style.PaddingX(func() float32 { return max(minimum, size.Get().Width*.03) }), style.PaddingY(func() float32 { return max(minimum, size.Get().Height*.03) }))
}

// BindPanelCorners clips the host window only when alpha is unavailable.
// Watching geometry separately keeps live colors out of the shape path.
func BindPanelCorners(w *mygo.Window, root ui.Element, radius float32) {
	if runtime.GOOS != "linux" || w == nil || platform.NativeWayland() {
		return
	}
	ui.Watch(root.Size().Get, func(size, _ ui.Size) {
		if size.Width > 0 && size.Height > 0 {
			platform.SetFallbackShape(w, func() []mygo.Rectangle { return outlineRegion(nil, size, radius) })
		}
	})
}

func BindOutline(w *mygo.Window, root ui.Element, shape *skinlayout.Shape, panelRadius float32) {
	if shape == nil {
		if w != nil && !w.IsDestroyed() {
			w.SetInputRegion(nil)
			BindPanelCorners(w, root, panelRadius)
		}
		return
	}
	radius := shape.Radius
	poly := newSilhouette(shape)
	root.Style(style.Radius(radius), style.Overflow(style.Clip))
	if poly != nil {
		root.Effect(poly).HitTest(func(x, y float32, r ui.Rect) bool { return poly.scaled(r).Contains(x, y) })
	}
	if w != nil {
		ui.Watch(root.Size().Get, func(size, _ ui.Size) {
			if !w.IsDestroyed() {
				runs := outlineRegion(poly, size, radius)
				w.SetInputRegion(runs)
				platform.SetFallbackShape(w, func() []mygo.Rectangle { return runs })
			}
		})
	}
}
