package main

import (
	"image"
	"image/color"
	"image/draw"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
)

var sourceIconMarker = color.RGBA{R: 233, G: 7, B: 189, A: 255}

func sourceIconBitmap() ui.ImageSource {
	pixels := image.NewRGBA(image.Rect(0, 0, 16, 16))
	draw.Draw(pixels, pixels.Bounds(), image.NewUniform(sourceIconMarker), image.Point{}, draw.Src)
	return ui.NewBitmap(pixels)
}

func sourceIconPixelCount(frame *image.RGBA) int {
	count := 0
	for y := range frame.Bounds().Dy() {
		for x := range frame.Bounds().Dx() {
			if frame.RGBAAt(x, y) == sourceIconMarker {
				count++
			}
		}
	}
	return count
}

func TestNativeHistorySourceIconPaint(t *testing.T) {
	const marker = "Editor"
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
			key := n.iconKey(protocol.DesktopEntry{Id: 42, Timestamp: 17, ContentType: "text"})
			n.cardIcons.cache.Complete(n.cardIcons.cache.Begin(t.Context(), key), sourceIconBitmap())
			v := ui.NewTester(n.windowContent(), 360, 440)
			count := sourceIconPixelCount(v.Image())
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

func TestNativeCardIconArrivesAfterFirstPaint(t *testing.T) {
	n := nativeMain{session: t.Context(), library: &Library{}}
	setHistoryInstance(&n.history, "icons")
	row := protocol.DesktopEntry{Id: 43, Timestamp: 19, ContentType: "text", SourceApp: "Editor", Tags: []string{}}
	key := n.iconKey(row)
	// Reserve the actual read slot before mounting. The slot is completed on
	// the UI thread below, without starting another request or a live service.
	load := n.cardIcons.cache.Begin(t.Context(), key)
	builds := 0
	view := ui.NewTester(func() {
		builds++
		n.cardSourceIcon(row)()
	}, 48, 40)
	if sourceIconPixelCount(view.Image()) > 0 {
		t.Fatal("unresolved source already painted")
	}
	n.cardIcons.complete(load, sourceIconBitmap())
	view.Frame()
	if sourceIconPixelCount(view.Image()) < 100 || builds != 1 {
		t.Fatalf("source icon did not replace the fallback locally, root builds %d", builds)
	}
}
