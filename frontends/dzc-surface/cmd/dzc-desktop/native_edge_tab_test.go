package main

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestRetainedDockTabMarkerAndReveal(t *testing.T) {
	for _, fixture := range []struct {
		name          string
		horizontal    bool
		width, height float32
	}{
		{"top", true, 76, 16},
		{"side", false, 16, 76},
	} {
		t.Run(fixture.name, func(t *testing.T) {
			reveals := 0
			frame := ui.NewTester(func() {
				drawDockTab(fixture.horizontal, func() { reveals++ })
			}, fixture.width, fixture.height)
			frame.Frame()
			center := ui.Point{X: fixture.width / 2, Y: fixture.height / 2}
			pixels := frame.Image()
			if pixels.RGBAAt(0, 0).A != 0 || pixels.RGBAAt(int(center.X), int(center.Y)).A != 200 {
				t.Fatal("the tab must paint a marker on a transparent surface")
			}
			frame.MoveTo(center)
			frame.MoveTo(ui.Point{X: center.X + 1, Y: center.Y})
			if reveals != 1 {
				t.Fatalf("pointer movement inside one tab requested %d reveals", reveals)
			}
			frame.ClickAt(center)
			if reveals != 2 {
				t.Fatal("clicking the tab did not request a reveal")
			}
		})
	}
}
