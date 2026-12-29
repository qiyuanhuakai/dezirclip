package quickpaste

import "testing"

func TestRingVisibilityWithoutAlpha(t *testing.T) {
	check := func(a ringInput, want bool, coords ...int) {
		t.Helper()
		runs := a.visibleRegion()
		if len(runs) > 16384 {
			t.Fatalf("oversize shape: %d runs", len(runs))
		}
		for i := 0; i < len(coords); i += 2 {
			x, y := coords[i], coords[i+1]
			hit := false
			for _, r := range runs {
				if x >= r.X && x < r.X+r.Width && y >= r.Y && y < r.Y+r.Height {
					hit = true
					break
				}
			}
			if hit != want {
				t.Errorf("visible(%+v, %d, %d) = %t", a, x, y, hit)
			}
		}
	}
	a := ringInput{width: 520, height: 520, slots: 8}
	check(a, true, 260, 260, 260, 40, 260, 140)
	check(a, true, 260, 215, 236, 244)
	// corner, hub gap, band separation and angular gap at pi/8
	check(a, false, 0, 0, 260, 194, 260, 87, 344, 56)
	a.single = true
	check(a, true, 260, 140)
	check(a, false, 260, 90)
	check(a, true, 260, 40, 260, 260)
	a = ringInput{width: 520, height: 264, dock: "top", slots: 5}
	check(a, true, 260, 16, 260, 52, 260, 132, 260, 215)
	check(a, false, 1, 1, 260, 66, 260, 260)
	for _, side := range []string{"left", "right"} {
		a = ringInput{width: 264, height: 520, dock: side, slots: 5}
		x := func(i int) int {
			if side == "right" {
				return a.width - 1 - i
			}
			return i
		}
		check(a, true, x(28), 260, x(72), 260, x(131), 260, x(221), 260)
		check(a, true, x(0), 260)
		check(a, false, x(0), 1, x(96), 18)
	}
	a = ringInput{width: 26, height: 54, dock: "left", slots: 5, tucked: true}
	check(a, true, 13, 27)
	check(a, false, 0, 0)
	check(ringInput{width: 520, height: 520, slots: 0}, false, 260, 260)
}
