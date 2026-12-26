package windowappearance

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/skinlayout"
)

func TestOutlineInputAndPaint(t *testing.T) {
	var shape skinlayout.Shape
	if err := json.Unmarshal([]byte(`{"kind":"path","commands":[["M",0.06,0],["L",0.94,0],["Q",1,0,1,0.06],["L",1,0.94],["C",1,1,1,1,0.94,1],["L",0,1],["L",0,0.06],["Z"]]}`), &shape); err != nil {
		t.Fatal(err)
	}
	poly := newSilhouette(&shape)
	if poly == nil {
		t.Fatal("missing silhouette")
	}
	for _, square := range []int{240, 520} {
		box := ui.Rect{W: float32(square), H: float32(square)}
		runs := outlineRegion(poly, ui.Size{Width: box.W, Height: box.H}, 0)
		if len(runs) == 0 || len(runs) >= square {
			t.Fatalf("scanline merging failed: %d", len(runs))
		}
		contains := func(x, y int) bool {
			for _, r := range runs {
				if x >= r.X && x < r.X+r.Width && y >= r.Y && y < r.Y+r.Height {
					return true
				}
			}
			return false
		}
		path := poly.scaled(box)
		for y := 0; y < square; y += 3 {
			for x := 0; x < square; x += 5 {
				if path.Contains(float32(x)+.5, float32(y)+.5) != contains(x, y) {
					if contains(x-1, y) != contains(x+1, y) {
						continue
					}
					t.Fatalf("visual and host paths disagree at (%d,%d)", x, y)
				}
			}
		}
		if contains(0, 0) || !contains(square/2, square/2) || !contains(square-1, square/2) {
			t.Fatal("corner or center input failure")
		}
	}
	v := ui.NewTester(func() {
		c := ui.Current()
		palette := *c.Theme()
		palette.Background = style.Transparent
		c.SetTheme(&palette)
		root := ui.Box().Style(style.Width(style.Fill), style.Height(style.Fill))
		BindOutline(nil, root, &shape, 0)
		root.Children(func() {
			elem := ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Background(style.RGB(8, 117, 140)))
			PadContent(elem, &shape, 0)
			elem.Children(func() { ui.Text("Title") })
		})
	}, 480, 420)
	for _, scale := range []float32{1, 1.5} {
		v.SetScale(scale)
		v.Advance(time.Second)
		img := v.Image()
		if img.RGBAAt(1, 1).A != 0 || img.RGBAAt(img.Bounds().Dx()/2, img.Bounds().Dy()/2).A < 250 {
			t.Fatalf("clip lost at scale %v: %v %v", scale, img.RGBAAt(1, 1), img.RGBAAt(img.Bounds().Dx()/2, img.Bounds().Dy()/2))
		}
		if title, ok := v.Find("Title"); !ok || title.X < 13 || title.Y < 11 {
			t.Fatalf("chrome must be inside protected inset, got %v", title)
		}
	}
}

func TestRoundedAndRectangularHostRegion(t *testing.T) {
	size := ui.Size{Width: 404, Height: 440}
	if outlineRegion(nil, size, 0) != nil {
		t.Fatal("rect must clear previous path")
	}
	runs := outlineRegion(nil, size, 22)
	if len(runs) < 2 || runs[0].X < 15 || runs[0].Width >= 404 || runs[len(runs)/2].Width != 404 {
		t.Fatalf("rounded silhouette: %v", runs)
	}
}
