package windowappearance

import (
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// RoundedRegion uses logical pixels so the platform adapter can scale
// the complete host region once, including any internal handles.
func RoundedRegion(rect mygo.Rectangle, radius float32) []mygo.Rectangle {
	if radius <= 0 && rect.Width > 0 && rect.Height > 0 {
		return []mygo.Rectangle{rect}
	}
	runs := outlineRegion(nil, ui.Size{Width: float32(rect.Width), Height: float32(rect.Height)}, radius)
	for i := range runs {
		runs[i].X += rect.X
		runs[i].Y += rect.Y
	}
	return runs
}

// PolygonRegion rasterizes a closed contour in window-local coordinates.
// Use the same scanline convention for custom outlines and radial menus.
func PolygonRegion(bounds ui.Size, points []ui.Point) []mygo.Rectangle {
	if bounds.Width <= 0 || bounds.Height <= 0 || len(points) < 3 || len(points) > 256 {
		return nil
	}
	poly := &silhouette{points: make([]ui.Point, len(points)+1)}
	for i, p := range points {
		poly.points[i] = ui.Point{X: p.X / bounds.Width, Y: p.Y / bounds.Height}
	}
	poly.points[len(points)] = poly.points[0]
	return outlineRegion(poly, bounds, 0)
}
