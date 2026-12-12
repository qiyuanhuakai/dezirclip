package main

import (
	"image"
	"image/color"
	"image/draw"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
)

func TestNativeHistorySourceIconPaint(t *testing.T) {
	const marker = "Editor"
	fill := color.RGBA{R: 233, G: 7, B: 189, A: 255}
	pixels := image.NewRGBA(image.Rect(0, 0, 16, 16))
	draw.Draw(pixels, pixels.Bounds(), image.NewUniform(fill), image.Point{}, draw.Src)
	for _, tc := range []struct {
		name      string
		compact   bool
		tags      []string
		timestamp int64
		expect    bool
	}{
		{"ordinary", false, []string{}, 17, true},
		{"tagged", false, []string{"Work"}, 17, true},
		{"compact", true, []string{}, 17, false},
		{"concealed", false, nil, 17, false},
		{"replaced", false, []string{}, 18, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			n := nativeMain{theme: "macos", mode: "light", preferences: map[string]string{"app.language": "en"}}
			if tc.compact {
				n.preferences["app.compact_mode"] = "true"
			}
			setHistoryRows(&n.history, []protocol.DesktopEntry{{Id: 42, Timestamp: tc.timestamp, SourceApp: marker, Preview: "Fixture", Tags: tc.tags, ContentType: "text"}})
			key := nativeCardKey{42, 17}
			n.cardIcons.cache.Complete(n.cardIcons.cache.Begin(t.Context(), key), ui.NewBitmap(pixels))
			v := ui.NewTester(n.view, 360, 440)
			frame := v.Image()
			count := 0
			for y := range frame.Bounds().Dy() {
				for x := range frame.Bounds().Dx() {
					if frame.RGBAAt(x, y) == fill {
						count++
					}
				}
			}
			if (count > 0) != tc.expect || tc.expect && count < 100 {
				t.Fatalf("painted %d icon pixels", count)
			}
			n.invalidateCardMedia(map[int64]struct{}{42: {}})
			if _, ok := n.cardIcons.cache.Lookup(key); ok {
				t.Fatal("icon retained after row invalidation")
			}
		})
	}
}
