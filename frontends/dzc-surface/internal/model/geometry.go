package model

import (
	"math"

	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
)

func NativeLocale(locale string) string {
	if locale == "tw" {
		return "zh-TW"
	}
	return locale
}

type Bounds struct{ X, Y, Width, Height int }

// MyGo's public window API uses DIPs; the parent sends physical coordinates.
func LogicalBounds(rect protocol.SurfacePhysicalRect, scale float64) (Bounds, bool) {
	if math.IsNaN(scale) || math.IsInf(scale, 0) || scale < 0.25 || scale > 16 || rect.X < math.MinInt32 || rect.X > math.MaxInt32 || rect.Y < math.MinInt32 || rect.Y > math.MaxInt32 || rect.Width == 0 || rect.Height == 0 || rect.Width > 16384 || rect.Height > 16384 {
		return Bounds{}, false
	}
	values := []float64{float64(rect.X) / scale, float64(rect.Y) / scale, float64(rect.Width) / scale, float64(rect.Height) / scale}
	for _, value := range values {
		if value < math.MinInt32 || value > math.MaxInt32 {
			return Bounds{}, false
		}
	}
	b := Bounds{int(math.Round(values[0])), int(math.Round(values[1])), int(math.Round(values[2])), int(math.Round(values[3]))}
	return b, b.Width > 0 && b.Height > 0
}
