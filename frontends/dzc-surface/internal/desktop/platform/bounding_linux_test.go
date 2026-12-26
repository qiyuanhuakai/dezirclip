package platform

import (
	"github.com/egoist/mygo"
	"testing"
)

func TestXShapeUsesPhysicalPixelsAndResetsUnrepresentableMasks(t *testing.T) {
	runs := []mygo.Rectangle{{X: 2, Y: 5, Width: 30, Height: 1}, {X: 1, Y: 6, Width: 33, Height: 17}}
	rects := xRectangles(runs, 2)
	if len(rects) != 2 || rects[1] != (xRectangle{2, 12, 66, 34}) {
		t.Fatalf("scaled shape: %v", rects)
	}
	if xRectangles(nil, 1) != nil || xRectangles(runs, 0) != nil {
		t.Fatal("missing surface needs a rectangular reset")
	}
	runs[1].Y = 20000
	if xRectangles(runs, 2) != nil {
		t.Fatal("overflowing coordinates would clip a different position")
	}
}
