package quickpaste

import "testing"

func TestFullAndDockedRingPassThrough(t *testing.T) {
	for _, tc := range []struct {
		dock               string
		w, h, x, y, dx, dy int
	}{
		{"", 520, 520, 260, 260, 0, 1},
		{"left", 264, 520, 0, 260, 1, 0},
		{"right", 264, 520, 263, 260, -1, 0},
		{"top", 520, 264, 260, 0, 0, 1},
	} {
		for _, single := range []bool{false, true} {
			frame := ringInput{width: tc.w, height: tc.h, dock: tc.dock, single: single, slots: 8}
			runs := frame.region()
			hit := func(x, y int) bool {
				for _, r := range runs {
					if x >= r.X && x < r.X+r.Width && y >= r.Y && y < r.Y+r.Height {
						return true
					}
				}
				return false
			}
			radial := func(offset int) bool { return hit(tc.x+tc.dx*offset, tc.y+tc.dy*offset) }
			if hit(2, 2) || hit(tc.w-3, tc.h-3) || radial(173) || radial(125) == single || !radial(215) {
				t.Fatalf("bad transparent regions in %+v, outer=%v, inner=%v gap=%v", frame, radial(215), radial(125), radial(173))
			}
			if tc.dock == "" && (hit(223, 220) || !hit(260, 260)) {
				t.Fatal("grip must be clickable, empty center must pass through")
			}
			frame.tucked = true
			if frame.region() != nil {
				t.Fatal("collapsed handle still uses the ring region")
			}
		}
	}
}
