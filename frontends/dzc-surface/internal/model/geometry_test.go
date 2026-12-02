package model

import (
	"math"
	"testing"

	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
)

func TestPhysicalCoordinatesMapNegativeOriginsAndDPI(t *testing.T) {
	bounds, ok := LogicalBounds(protocol.SurfacePhysicalRect{X: -1200, Y: -150, Width: 840, Height: 660}, 1.5)
	if !ok || bounds != (Bounds{X: -800, Y: -100, Width: 560, Height: 440}) {
		t.Fatalf("wrong DPI conversion: %+v", bounds)
	}
}

func TestInvalidWindowGeometryIsRejected(t *testing.T) {
	for _, scale := range []float64{0, -1, math.NaN(), math.Inf(1), 100} {
		if _, ok := LogicalBounds(protocol.SurfacePhysicalRect{Width: 560, Height: 440}, scale); ok {
			t.Fatalf("accepted scale %v", scale)
		}
	}
	for _, rect := range []protocol.SurfacePhysicalRect{{Width: 0, Height: 1}, {X: math.MaxInt32 + 1, Width: 1, Height: 1}, {Width: 20000, Height: 1}} {
		if _, ok := LogicalBounds(rect, 1); ok {
			t.Fatalf("accepted rectangle %+v", rect)
		}
	}
}

func TestTraditionalChineseUsesNativeLocaleIdentifier(t *testing.T) {
	if NativeLocale("tw") != "zh-TW" || NativeLocale("zh") != "zh" || NativeLocale("en") != "en" {
		t.Fatal("invalid native locale mapping")
	}
}
