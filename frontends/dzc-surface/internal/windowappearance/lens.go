package windowappearance

import (
	"image"
	"math"
)

// A DWM thumbnail maps one source rectangle onto one destination. Adjacent
// strips share sample endpoints. Both ends taper back to the unwarped desktop.
type lensStrip struct {
	dst, src image.Rectangle
	alpha    byte
}

func lensStrips(size image.Point, radius int, scale float64) []lensStrip {
	w, h := size.X, size.Y
	if min(w, h) < 100 || scale <= 0 {
		return nil
	}
	var strips []lensStrip
	px := func(v int) int { return int(math.Round(float64(v) * scale)) }
	// Depth, sampling depth, strength. The outer shoulder compresses
	// detail, the inner slope stretches it and fades into the clear center.
	stops := [][3]int{
		{1, 1, 162}, {2, 5, 216}, {4, 11, 244}, {6, 16, 252},
		{9, 18, 244}, {12, 20, 217}, {16, 22, 177}, {21, 24, 89}, {28, 28, 0},
	}
	for i, end := range stops[1:] {
		start := stops[i]
		d, e, a, b := px(start[0]), px(end[0]), px(start[1]), px(end[1])
		if d >= e || a >= b || 2*max(b, e) >= min(w, h) {
			continue
		}
		inset := d
		if d < radius {
			inset = max(inset, radius-int(math.Sqrt(float64(d)*(2*float64(radius)-float64(d)))))
		}
		side := max(inset, e)
		if 2*side >= min(w, h) {
			continue
		}
		alpha := byte(start[2])
		strips = append(strips,
			lensStrip{image.Rect(inset, d, w-inset, e), image.Rect(inset, a, w-inset, b), alpha},
			lensStrip{image.Rect(inset, h-e, w-inset, h-d), image.Rect(inset, h-b, w-inset, h-a), alpha},
			lensStrip{image.Rect(d, side, e, h-side), image.Rect(a, side, b, h-side), alpha},
			lensStrip{image.Rect(w-e, side, w-d, h-side), image.Rect(w-b, side, w-a, h-side), alpha})
	}
	return strips
}

type lensSource struct {
	id     uintptr
	rect   image.Rectangle
	opaque bool
}
type lensTile struct {
	source uintptr
	lensStrip
}

// Only map spans for which BOTH the original and displaced pixels belong
// to the frontmost eligible window. An unsupported window still occludes
// everything behind it. Never reveal covered pixels at an overlap.
func lensTiles(strips []lensStrip, sources []lensSource) []lensTile {
	const limit = 80
	var result []lensTile
	for _, s := range strips {
		vertical := s.src.Min.X != s.dst.Min.X || s.src.Max.X != s.dst.Max.X
		union := s.src.Union(s.dst)
		remaining := []image.Rectangle{union}
		for _, window := range sources {
			if len(remaining) == 0 {
				break
			}
			if !window.rect.Overlaps(union) {
				continue
			}
			next := make([]image.Rectangle, 0, len(remaining)+1)
			for _, r := range remaining {
				piece := r.Intersect(window.rect)
				if piece.Empty() {
					next = append(next, r)
					continue
				}
				left, right := r, r
				if vertical {
					left.Max.Y, right.Min.Y = piece.Min.Y, piece.Max.Y
				} else {
					left.Max.X, right.Min.X = piece.Min.X, piece.Max.X
				}
				if !left.Empty() {
					next = append(next, left)
				}
				if !right.Empty() {
					next = append(next, right)
				}
				if !window.opaque || vertical && piece.Dx() != union.Dx() || !vertical && piece.Dy() != union.Dy() {
					continue
				}
				clip := lensStrip{s.dst.Intersect(piece), s.src.Intersect(piece).Sub(window.rect.Min), s.alpha}
				// A normal offset alone cannot bend horizontal lines on the
				// sides. Stretch a little along the tangent, within the already
				// visible span, so we never sample across another window.
				if vertical {
					delta := (s.src.Min.X - s.dst.Min.X + s.src.Max.X - s.dst.Max.X) / 3
					if delta < 0 {
						clip.src.Min.Y += min(-delta, clip.src.Dy()/8)
					} else {
						clip.src.Max.Y -= min(delta, clip.src.Dy()/8)
					}
				}
				if !clip.dst.Empty() && !clip.src.Empty() {
					result = append(result, lensTile{window.id, clip})
				}
				if len(result) == limit {
					// Outer strips are generated first. Preserve those on a
					// crowded desktop rather than losing the entire effect.
					return result
				}
			}
			remaining = next
		}
	}
	return result
}
