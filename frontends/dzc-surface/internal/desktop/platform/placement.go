package platform

import (
	"math"

	"github.com/egoist/mygo"
)

// VisiblePosition constrains a window to the work area and retains a docked edge.
func VisiblePosition(bounds, area mygo.Rectangle, docked bool) mygo.Point {
	axis := func(value, origin, space, size int) int {
		margin := min(16, max(0, (space-size)/2))
		if docked {
			margin = 0
		}
		return max(origin+margin, min(value, origin+max(0, space-size)-margin))
	}
	return mygo.Point{X: axis(bounds.X, area.X, area.Width, bounds.Width), Y: axis(bounds.Y, area.Y, area.Height, bounds.Height)}
}

// NearCursor places a window near the cursor inside the monitor work area.
func NearCursor(cursor mygo.Point, work mygo.Rectangle, width, height int) mygo.Point {
	const gap = 12
	const margin = 16
	x := cursor.X - width/2
	y := cursor.Y + gap
	if y+height > work.Y+work.Height {
		y = cursor.Y - gap - height
		if y < work.Y {
			y = work.Y + work.Height - height - margin
		}
	}
	limit := func(v, origin, available, size int) int {
		if size >= available {
			return origin
		}
		inset := min(margin, (available-size)/2)
		return max(origin+inset, min(v, origin+available-size-inset))
	}
	return mygo.Point{X: limit(x, work.X, work.Width, width), Y: limit(y, work.Y, work.Height, height)}
}

// PreviewParentArea converts a physical monitor work area into the coordinate system of the parent.
// Leave two physical pixels for the native flyout's anchor and DPI rounding.
func PreviewParentArea(parent mygo.Rectangle, origin mygo.Point, work mygo.Rectangle, scale float64) mygo.Rectangle {
	if scale <= 0 {
		return mygo.Rectangle{}
	}
	left := int(math.Ceil(float64(work.X-origin.X+2) / scale))
	top := int(math.Ceil(float64(work.Y-origin.Y+2) / scale))
	right := int(math.Floor(float64(work.X+work.Width-origin.X-2) / scale))
	bottom := int(math.Floor(float64(work.Y+work.Height-origin.Y-2) / scale))
	return mygo.Rectangle{X: parent.X + left, Y: parent.Y + top, Width: right - left, Height: bottom - top}
}

// ScaledSize rounds a native size into the destination coordinate system.
func ScaledSize(width, height int, scale float64) mygo.Size {
	return mygo.Size{Width: int(math.Round(float64(width) * scale)), Height: int(math.Round(float64(height) * scale))}
}
