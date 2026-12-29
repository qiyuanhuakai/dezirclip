package windowappearance

import (
	"image"
	"testing"
)

func TestLensVisiblePixelsOnly(t *testing.T) {
	for _, scale := range []float64{1, 1.25, 1.5, 2, 3} {
		bounds := image.Rect(0, 0, 593, 744)
		strips := lensStrips(bounds.Size(), int(14*scale), scale)
		if len(strips) != 32 {
			t.Fatalf("strips %d", len(strips))
		}
		for i, s := range strips {
			if s.dst.Empty() || s.src.Empty() || !s.dst.In(bounds) || !s.src.In(bounds) || s.dst.Overlaps(bounds.Inset(int(29*scale))) {
				t.Fatal(s)
			}
			for _, p := range strips[:i] {
				if s.dst.Overlaps(p.dst) {
					t.Fatalf("overlap %+v and %+v", s, p)
				}
			}
		}
		stack := []lensSource{
			{1, image.Rect(120, 0, 260, 100), false},
			{2, image.Rect(180, -5, 360, 680), true},
			{3, image.Rect(-30, -12, 710, 830), true},
		}
		result := lensTiles(strips, stack)
		if len(result) < 20 || len(result) > 80 {
			t.Fatal(len(result))
		}
		seen := map[uintptr]bool{}
		for _, p := range result {
			seen[p.source] = true
			src := p.src.Add(stack[p.source-1].rect.Min)
			if !src.In(stack[p.source-1].rect) || !p.dst.In(stack[p.source-1].rect) {
				t.Fatal(p)
			}
			for _, front := range stack[:p.source-1] {
				if src.Overlaps(front.rect) || p.dst.Overlaps(front.rect) {
					t.Fatalf("covered pixels %+v", p)
				}
			}
		}
		if seen[1] || !seen[2] || !seen[3] {
			t.Fatal(seen)
		}
	}
}
func TestLensDegenerateAndUnsupported(t *testing.T) {
	if lensStrips(image.Pt(4, 3), 12, 1) != nil {
		t.Fatal("small window")
	}
	r := image.Rect(0, 0, 300, 420)
	if len(lensTiles(lensStrips(r.Size(), 16, 1), []lensSource{{2, r, false}, {3, r, true}})) > 0 {
		t.Fatal("unsupported foreground must occlude")
	}
}

func TestLensBendsHorizontalDetailOnBothSides(t *testing.T) {
	for _, scale := range []float64{1, 1.25, 1.5, 2} {
		r := image.Rect(0, 0, 600, 740)
		tiles := lensTiles(lensStrips(r.Size(), 20, scale), []lensSource{{1, r, true}})
		var left, right int
		for _, tile := range tiles {
			if tile.dst.Dy() < r.Dy()/2 {
				continue
			}
			if tile.dst.Min.X < r.Dx()/2 {
				left = max(left, tile.dst.Max.Y-tile.src.Max.Y)
			} else {
				right = max(right, tile.src.Min.Y-tile.dst.Min.Y)
			}
		}
		if min(left, right) < int(5*scale) {
			t.Fatalf("scale %g, tangent %d / %d", scale, left, right)
		}
	}
}

func TestLensPreservesOuterStripsOnCrowdedDesktop(t *testing.T) {
	r := image.Rect(0, 0, 800, 740)
	var stack []lensSource
	for i := range 8 {
		stack = append(stack, lensSource{uintptr(i + 1), image.Rect(100*i, 0, 100*i+100, 740), true})
	}
	got := lensTiles(lensStrips(r.Size(), 20, 1), stack)
	if len(got) != 80 {
		t.Fatalf("expected bounded partial lens, got %d tiles", len(got))
	}
}
