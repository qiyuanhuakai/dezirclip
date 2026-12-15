package main

import (
	"fmt"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// Windows CI also runs this against the packaged toolkit with the next
// display frame already queued when the wheel notch arrives.
func TestSettingsAboutWheelReversesAtBothEnds(t *testing.T) {
	for _, theme := range []string{"retro", "macos", "liquid-glass", "mica", "acrylic", "scifi"} {
		for _, size := range [][2]float32{{352, 380}, {360, 608}, {400, 660}} {
			t.Run(fmt.Sprintf("%s/%gx%g", theme, size[0], size[1]), func(t *testing.T) {
				n := nativeMain{theme: theme, mode: "light", preferences: map[string]string{"app.language": "zh"}}
				v := ui.NewTester(n.windowContent(), size[0], size[1])
				n.viewAction(n.openSettings)()
				v.Advance(time.Second)
				scroll := n.settingsStackScroll
				v.Scroll(ui.Point{X: size[0] / 2, Y: size[1] / 2}, 0, scroll.MaxY())
				label := n.text("about_settings")
				if err := v.Click(label); err != nil {
					t.Fatal(err)
				}
				v.Advance(time.Second)
				if !n.settingsOpen["about"].Peek() || scroll.MaxY() <= 99 {
					t.Fatal("expected an expanded, scrollable About section")
				}
				// Keep the pointer still. Resizing or dragging the thumb can
				// mask a lost reversal by forcing another frame.
				for _, y := range []float32{100, size[1] / 2, size[1] - 36} {
					p := ui.Point{X: size[0] / 2, Y: y}
					v.MoveTo(p)
					for _, dir := range []float32{1, -1} {
						v.Scroll(p, 0, dir*scroll.MaxY())
						v.Advance(300 * time.Millisecond)
						at := scroll.Y()
						if dir > 0 && at != scroll.MaxY() || dir < 0 && at != 0 {
							t.Fatalf("did not reach edge at %v: %v/%v", p, at, scroll.MaxY())
						}
						v.Wheel(p, 0, 99*dir, false, 0)
						v.Wheel(p, 0, -99*dir, false, 0)
						v.Advance(300 * time.Millisecond)
						if got, want := scroll.Y(), at-99*dir; got != want {
							t.Errorf("wheel at %v from %v: got %v, want %v", p, at, got, want)
						}
					}
				}
			})
		}
	}
}

func TestSettingsWheelAfterChoosingSection(t *testing.T) {
	for _, width := range []float32{360, 670} {
		n := nativeMain{theme: "liquid-glass", mode: "light", showSettings: true, preferences: map[string]string{"app.language": "en"}}
		v := ui.NewTester(n.windowContent(), width, 608)
		heading := n.text("appearance_settings")
		if err := v.Click(heading); err != nil {
			t.Fatal(err)
		}
		v.Advance(time.Second)
		scroll := n.settingsStackScroll
		if width >= nativeSplitWidth {
			scroll = n.settingsScroll
		}
		r, ok := v.Find(heading)
		if !ok || scroll.MaxY() <= 0 {
			t.Fatalf("missing scrollable section at %v", width)
		}
		point := r.Center()
		v.MoveTo(point)
		v.Wheel(point, 0, 99, false, 0)
		v.Advance(300 * time.Millisecond)
		if scroll.Y() <= 0 {
			t.Errorf("width %v wheel at heading %v after click did not move the opened card (max %v)", width, point, scroll.MaxY())
		}
		v.Scroll(point, 0, -99)
		v.Advance(300 * time.Millisecond)
		if scroll.Y() != 0 {
			t.Errorf("width %v reverse wheel left offset %v", width, scroll.Y())
		}
	}
}

func TestSettingsWheelLeavesShortRailScrollable(t *testing.T) {
	n := nativeMain{theme: "macos", mode: "light", showSettings: true, settingsSection: "clipboard", preferences: map[string]string{"app.language": "en"}}
	v := ui.NewTester(n.windowContent(), 740, 310)
	point := ui.Point{X: 80, Y: 160}
	v.Scroll(point, 0, 800)
	if n.settingsScroll.Y() != 0 {
		t.Fatal("scrolling the short navigation moved the detail view")
	}
	v.Scroll(point, 0, 70)
	if n.settingsScroll.Y() <= 0 {
		t.Fatal("wheel stopped at the end of the navigation")
	}
	old := n.settingsScroll.Y()
	v.Scroll(point, 0, -40)
	if n.settingsScroll.Y() != old {
		t.Fatal("scrolling up did not give navigation priority")
	}
}

func TestSettingsWheelOverSectionBodyAndFooter(t *testing.T) {
	for _, section := range []string{"general", "clipboard", "privacy", "appearance", "applications", "data", "tools", "about"} {
		t.Run(section, func(t *testing.T) {
			n := nativeMain{theme: "liquid-glass", mode: "light", showSettings: true, settingsSection: section, preferences: map[string]string{"app.language": "en"}}
			view := ui.NewTester(n.windowContent(), 670, 430)
			view.Advance(time.Second)
			detail := n.settingsScroll
			wheel := func(point ui.Point, dy float32) {
				view.MoveTo(point)
				view.Wheel(point, 0, dy, false, 0)
				view.Advance(350 * time.Millisecond)
			}
			wheel(ui.Point{X: 335, Y: 164}, 63)
			if detail.MaxY() > 0 && detail.Y() <= 0 {
				t.Fatal("wheel over the section did not move the detail view")
			}
			footer, ok := view.Find(n.text("feedback"))
			if !ok {
				t.Fatal("missing footer")
			}
			wheel(footer.Center(), -63)
			if detail.Y() != 0 {
				t.Fatalf("reverse wheel over the footer left offset %v", detail.Y())
			}
		})
	}
}
