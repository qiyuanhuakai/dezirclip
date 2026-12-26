package quickpaste

import (
	"math"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/internal/desktop/platform"
)

// Derive the host input region once per changed silhouette. An element
// hit test alone cannot pass mouse events to the application underneath.
type ringInput struct {
	width, height  int
	dock           string
	single, tucked bool
	slots          int
}

func (p *Panel) bindRingInput(layer ui.Element) {
	w := p.window
	if w == nil {
		return
	}
	size := layer.Size()
	ui.Watch(func() ringInput {
		g := p.ringGeometry.Get()
		bounds := size.Get()
		return ringInput{int(bounds.Width + .5), int(bounds.Height + .5), g.dock, p.singleRing, g.tucked, g.slots}
	}, func(in, _ ringInput) {
		if w != p.window || w.IsDestroyed() {
			return
		}
		if p.lastInput != in {
			p.lastInput = in
			w.SetInputRegion(in.region())
			platform.SetFallbackShape(w, in.visibleRegion)
		}
	})
}

func (a ringInput) geometry() (float64, float64, float64, []mygo.Rectangle) {
	if a.width < 1 || a.height < 1 || a.width > 1024 || a.height > 1024 || a.tucked || a.slots <= 0 {
		return 0, 0, 0, nil
	}
	w, h := float64(a.width), float64(a.height)
	cx, cy := w/2, h/2
	radius := min(cx, cy) - 4
	gripX, gripY := ringGripOrigin(float32(w), float32(h), a.dock)
	result := []mygo.Rectangle{{X: int(gripX), Y: int(gripY), Width: int(ringGripWidth), Height: int(ringGripHeight)}}
	switch a.dock {
	case "top":
		cy = 0
		radius = min(cx, h) - 4
		result = append(result, mygo.Rectangle{X: (a.width - 30) / 2, Y: 40, Width: 30, Height: 22})
	case "left", "right":
		cx = 0
		x := 56
		if a.dock == "right" {
			cx = w
			x = a.width - 86
		}
		radius = min(cy-4, w-8)
		result = append(result, mygo.Rectangle{X: x, Y: (a.height - 22) / 2, Width: 30, Height: 22})
	}
	return cx, cy, radius, result
}

func (a ringInput) region() []mygo.Rectangle {
	cx, cy, radius, result := a.geometry()
	if radius < 1 {
		return nil
	}
	// Preserve the empty center and the clear space between rings. Angular
	// gaps belong to adjacent sectors so a drag can cross between them.
	bands := [][2]float64{{.69 * radius, radius}}
	if !a.single {
		bands = append(bands, [2]float64{.28 * radius, .66 * radius})
	}
	for y := 0; y < a.height; y++ {
		dy := float64(y) + .5 - cy
		for _, band := range bands {
			if math.Abs(dy) >= band[1] {
				continue
			}
			outer := math.Sqrt(band[1]*band[1] - dy*dy)
			inner := math.Sqrt(max(0, band[0]*band[0]-dy*dy))
			appendRun := func(start, end float64) {
				x0, x1 := max(0, int(math.Round(start))), min(a.width, int(math.Round(end)))
				if x1 > x0 {
					result = append(result, mygo.Rectangle{X: x0, Y: y, Width: x1 - x0, Height: 1})
				}
			}
			if inner == 0 {
				appendRun(cx-outer, cx+outer)
			} else {
				appendRun(cx-outer, cx-inner)
				appendRun(cx+inner, cx+outer)
			}
		}
	}
	return result
}
