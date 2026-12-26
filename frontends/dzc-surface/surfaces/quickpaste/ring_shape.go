package quickpaste

import (
	"math"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/internal/windowappearance"
)

// A non-composited X11 desktop needs a binary outline. Keep the input
// bands above the transparent gaps on platforms supporting alpha, but
// leave real holes wherever the compositor cannot blend transparent pixels.
func (a ringInput) visibleRegion() []mygo.Rectangle {
	if a.tucked {
		return windowappearance.RoundedRegion(mygo.Rectangle{Width: a.width, Height: a.height}, 8)
	}
	cx, cy, radius, handles := a.geometry()
	if radius < 1 || a.slots > 64 {
		return nil
	}
	result := windowappearance.RoundedRegion(handles[0], 12)
	if len(handles) > 1 {
		result = append(result, windowappearance.RoundedRegion(handles[1], 8)...)
	}
	size := ui.Size{Width: float32(a.width), Height: float32(a.height)}
	// Mirror patterns.RadialMenu's clipped paths including its gaps
	// and the half-step offset on a docked edge. This runs on size or
	// layout changes, never on pointer motion or selection.
	start, span, offset, dir := -math.Pi/2, 2*math.Pi, 0.0, 1.0
	switch a.dock {
	case "top":
		start, span, offset, dir = 0, math.Pi, .5, -1
	case "left", "right":
		span, offset = math.Pi, .5
		if a.dock == "right" {
			dir = -1
		}
	}
	band := func(count int, inner, outer float64) {
		step := span / float64(count)
		half := step/2 - min(.018, step/4)
		const samples = 18
		var points [2 * (samples + 1)]ui.Point
		for i := range count {
			mid := start + step*(float64(i)+offset)
			for j := range samples + 1 {
				sin, cos := math.Sincos(mid - half + 2*half*float64(j)/samples)
				at := func(r float64) ui.Point { return ui.Point{X: float32(cx + dir*r*cos), Y: float32(cy + r*sin)} }
				points[j] = at(outer)
				points[len(points)-1-j] = at(inner)
			}
			result = append(result, windowappearance.PolygonRegion(size, points[:])...)
		}
	}
	band(a.slots, .69*radius, radius)
	if !a.single {
		band(len(ringCategories), .28*radius, .66*radius)
	}
	return result
}
