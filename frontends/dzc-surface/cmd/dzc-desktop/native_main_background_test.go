package main

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/color"
	"image/draw"
	"image/gif"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
)

func TestNativeBackgroundLayerFollowsThemeAndAuthorizedEpoch(t *testing.T) {
	imageData := image.NewRGBA(image.Rect(0, 0, 40, 30))
	shade := color.RGBA{R: 220, G: 10, B: 130, A: 255}
	draw.Draw(imageData, imageData.Bounds(), image.NewUniform(shade), image.Point{}, draw.Src)
	bitmap := ui.NewBitmap(imageData)
	for _, theme := range []string{"mica", "acrylic", "liquid-glass", "macos", "retro", "scifi"} {
		t.Run(theme, func(t *testing.T) {
			n := nativeMain{theme: theme, mode: "light", preferences: map[string]string{
				"app.language":    "en",
				backgroundSetting: "fixture.png", "app.custom_background_opacity": "100", "app.surface_opacity": "0",
			}}
			setHistoryState(&n.history, protocol.RuntimeState{ServiceInstanceId: "host", PrivacyEpoch: 3})
			n.configureThemes(theme, "", "")
			n.background = nativeBackground{key: nativeBackgroundKey{"fixture.png", "host", 3}, bitmap: bitmap}
			tester := ui.NewTester(n.windowContent(), 360, 420)
			sample := func() color.RGBA { return tester.Image().RGBAAt(320, 385) }
			supported := theme == "mica" || theme == "acrylic" || theme == "liquid-glass"
			if (sample() == shade) != supported {
				t.Fatalf("theme %s wallpaper sample is %v", theme, sample())
			}
			if !supported {
				return
			}
			if err := tester.Click("Settings"); err != nil || !n.showSettings {
				t.Fatalf("the foreground settings button is inaccessible over the wallpaper: %v", err)
			}
			n.closeSettings()
			n.preferences["app.custom_background_opacity"] = "50"
			n.syncNativeView()
			tester.Frame()
			if alpha := sample().A; alpha < 127 || alpha > 128 {
				t.Fatalf("wallpaper alpha = %d, want 50%%", alpha)
			}
			n.preferences[backgroundSetting] = "replacement.png"
			pending := n.backgroundKey(n.history.State())
			n.background.pending = &pending
			n.syncNativeView()
			tester.Frame()
			if alpha := sample().A; alpha < 127 || alpha > 128 {
				t.Fatalf("loading a replacement blanked the current wallpaper: %v", sample())
			}
			nextShade := color.RGBA{R: 10, G: 220, B: 130, A: 255}
			pixels := image.NewRGBA(imageData.Bounds())
			draw.Draw(pixels, pixels.Bounds(), image.NewUniform(nextShade), image.Point{}, draw.Src)
			n.background.key, n.background.bitmap = pending, ui.NewBitmap(pixels)
			n.background.pending = nil
			n.syncNativeView()
			tester.Frame()
			tester.Advance(nativeAppearanceMotion / 2)
			if mixed := sample(); mixed.R <= 5 || mixed.G <= 5 {
				t.Fatalf("wallpaper replacement did not crossfade: %v", mixed)
			}
			state := n.history.State()
			state.PrivacyEpoch++
			setHistoryState(&n.history, state)
			n.syncNativeView()
			tester.Frame()
			if alpha := sample().A; alpha != 0 {
				t.Fatalf("old wallpaper survived the privacy epoch: %v", sample())
			}
		})
	}
}

func TestNativeBackgroundOpacityPreviewsBeforeSaving(t *testing.T) {
	n := nativeMain{theme: "liquid-glass", mode: "light", showSettings: true, settingsWide: true, settingsSection: "appearance", preferences: map[string]string{
		"app.language": "en", backgroundSetting: "fixture.png", "app.custom_background_opacity": "20", "app.surface_opacity": "0",
	}}
	setHistoryState(&n.history, protocol.RuntimeState{ServiceInstanceId: "host", PrivacyEpoch: 3})
	pixels := image.NewRGBA(image.Rect(0, 0, 2, 2))
	draw.Draw(pixels, pixels.Bounds(), image.NewUniform(color.RGBA{220, 10, 130, 255}), image.Point{}, draw.Src)
	n.background = nativeBackground{key: n.backgroundKey(n.history.State()), bitmap: ui.NewBitmap(pixels)}
	const width, height = 720, 1400
	view := ui.NewTester(n.windowContent(), width, height)
	label, found := view.Find(n.text("background_opacity"))
	if !found {
		t.Fatal("missing background opacity slider")
	}
	alpha := func() uint8 { return view.Image().RGBAAt(width-18, height-18).A }
	before := alpha()
	y := label.Y + label.H + 8
	point := ui.Point{X: width - 130, Y: y}
	view.Press(ui.Point{X: width - 174, Y: y}, 0)
	view.MoveTo(point)
	view.Advance(250 * time.Millisecond)
	if stored := nativeBackgroundOpacity.value(n.preferences); stored != 20 || n.currentBackgroundOpacity() <= stored {
		t.Fatalf("stored opacity %d, preview %d", stored, n.currentBackgroundOpacity())
	}
	if live := alpha(); live <= before {
		t.Fatalf("drag did not update wallpaper alpha: %d -> %d", before, live)
	}
	n.closeSettings()
	n.syncNativeView()
	view.Release(point)
	view.Frame()
	if n.background.opacityDraft != nil || alpha() != before {
		t.Fatalf("closing settings kept the preview: alpha %d, want %d", alpha(), before)
	}
}

func TestNativeBackgroundGIFCompositionAndLoops(t *testing.T) {
	red, green, blue := color.RGBA{R: 255, A: 255}, color.RGBA{G: 255, A: 255}, color.RGBA{B: 255, A: 255}
	palette := color.Palette{red, green, blue}
	a := image.NewPaletted(image.Rect(0, 0, 3, 2), palette)
	b := image.NewPaletted(image.Rect(1, 0, 2, 2), palette)
	c := image.NewPaletted(image.Rect(2, 0, 3, 2), palette)
	b.Pix[0], b.Pix[1], c.Pix[0], c.Pix[1] = 1, 1, 2, 2
	var encoded bytes.Buffer
	if err := gif.EncodeAll(&encoded, &gif.GIF{
		Image: []*image.Paletted{a, b, c}, Delay: []int{0, 4, 5}, LoopCount: 1,
		Disposal: []byte{gif.DisposalNone, gif.DisposalPrevious, gif.DisposalBackground},
	}); err != nil {
		t.Fatal(err)
	}
	payload := base64.StdEncoding.EncodeToString(encoded.Bytes())
	if bitmap, _ := decodeNativeBackground("data:image/png;base64," + payload); bitmap != nil {
		t.Fatal("incompatible MIME type was accepted")
	}
	bitmap, animation := decodeNativeBackground("data:image/gif;base64," + payload)
	if bitmap == nil || animation == nil {
		t.Fatal("animated wallpaper was dropped")
	}
	if delay, ok := animation.nextDelay(); delay != 100*time.Millisecond || !ok {
		t.Fatalf("zero-delay frame was not normalized: %s, %v", delay, ok)
	}
	if sample := animation.advance().RGBAAt(1, 0); sample != green {
		t.Fatalf("offset frame is %v, want green", sample)
	}
	frame := animation.advance()
	if frame.RGBAAt(1, 0) != red || frame.RGBAAt(2, 0) != blue {
		t.Fatal("restore-previous disposal did not restore the first frame behind the current frame")
	}
	frame = animation.advance()
	if frame.RGBAAt(1, 0) != red || frame.RGBAAt(2, 0) != red {
		t.Fatal("loop did not begin with the original first frame")
	}
	animation.advance()
	animation.advance()
	if _, ok := animation.nextDelay(); ok {
		t.Fatal("finite animation started an extra loop")
	}
	if backgroundGIFWithinBudget(encoded.Bytes()[:encoded.Len()-2]) {
		t.Fatal("truncated animation was accepted")
	}
}
