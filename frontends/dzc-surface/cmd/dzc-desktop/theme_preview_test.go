package main

import (
	"bytes"
	"crypto/sha256"
	"fmt"

	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/themefile"
)

func TestThemePreviewOptions(t *testing.T) {
	dir := t.TempDir()
	base := []string{"--source", filepath.Join(dir, "theme.json")}
	for _, bad := range [][]string{{"--language", "invalid"}, {"--scene", "all"}, {"--mode", "both"}, {"--output", dir, "--watch"}, {"--time-ms", "60001"}, {"--scale", "NaN"}, {"--scale", "-1"}, {"--width", "1800"}, {"--dock", "bottom"}, {"stray"}} {
		if _, err := parseSampleOptions(append(base, bad...)); err == nil {
			t.Fatalf("accepted %q", bad)
		}
	}
	o, err := parseSampleOptions(append(base, "--output", dir, "--mode", "both", "--scene", "all"))
	if err != nil {
		t.Fatal(err)
	}
	if err = (&sampleTheme{}).export(o); err == nil {
		t.Fatal("overwrote a directory")
	}
	if _, err = os.Stat(dir); err != nil {
		t.Fatal("deleted a pre-existing output")
	}
}

func irisProject(t *testing.T) (protocol.DesktopThemePackage, []byte) {
	t.Helper()
	dir := filepath.Join("..", "..", "..", "..", "design", "iris")
	read := func(name string) []byte {
		t.Helper()
		b, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	var doc themefile.Document
	if err := json.Unmarshal(read("theme.json"), &doc); err != nil {
		t.Fatal(err)
	}
	doc.Format = "deziro-native-theme"
	archive, err := themefile.Pack(doc, []themefile.Input{
		{ID: "grain", Path: "assets/grain.png", Data: read("assets/grain.png")},
		{ID: "iris", Path: "assets/iris.svg", Data: read("assets/iris.svg")},
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	verified, err := themefile.Read(bytes.NewReader(archive), nil)
	if err != nil {
		t.Fatal(err)
	}
	meta, err := json.Marshal(nativeBundle{Format: verified.Manifest.Format, Size: len(archive), SHA256: fmt.Sprintf("%x", sha256.Sum256(archive)), Resources: verified.Manifest.Resources})
	if err != nil {
		t.Fatal(err)
	}
	bundle := json.RawMessage(meta)
	e := sampleIris(t)
	e.Native, e.Recipe, e.Bundle = &doc.Native, &doc.Recipe, &bundle
	return e, archive
}

func TestThemePreviewClock(t *testing.T) {
	entry, _ := irisProject(t)
	for at, want := range map[int]float32{0: 0, 2400: .5, 4800: 1, 6000: .25} {
		if v, ok := samplePhase(&entry, at); !ok || v != want {
			t.Fatalf("at %dms: %v,%v", at, v, ok)
		}
	}
	v := json.RawMessage(`{"layers":[{"paint":{"animation":{"durationMs":500}}},{"paint":{"animation":{"durationMs":1000}}}]}`)
	if _, ok := samplePhase(&protocol.DesktopThemePackage{Native: &v}, 250); ok {
		t.Fatal("independent clocks collapsed into one")
	}
}

func TestThemePreviewScenes(t *testing.T) {
	entry, archive := irisProject(t)
	o, err := parseSampleOptions([]string{"--source", filepath.Join(t.TempDir(), "iris.theme.json"), "--width", "1024", "--time-ms", "0"})
	if err != nil {
		t.Fatal(err)
	}
	draw := func() (sampleFrame, []byte) {
		s, err := o.compile(&entry, archive)
		if err != nil {
			t.Fatal(err)
		}
		f, img, err := s.render(o)
		if err != nil {
			t.Fatal(err)
		}
		if !f.Synthetic || f.Language != o.language || f.ID != "iris" || img.Bounds().Empty() {
			t.Fatal("missing synthetic scene")
		}
		return f, bytes.Clone(img.Pix)
	}
	first, pixels := draw()
	if first.Columns != 3 || first.Layout != "wide" || !first.Background || first.Material.Effective != "image-blur" {
		t.Fatalf("%d %s %v", first.Columns, first.Layout, first.Material)
	}
	for _, locale := range []string{"zh", "tw"} {
		o.language = locale
		_, translated := draw()
		if bytes.Equal(pixels, translated) {
			t.Fatalf("unchanged sample for language %s", locale)
		}
	}
	o.language = "en"
	o.timeMS = 2400
	_, mid := draw()
	if bytes.Equal(pixels, mid) {
		t.Fatal("keyframes not drawn")
	}
	o.noBlur, o.reduceMotion = true, true
	f, a := draw()
	if f.Background || f.Material.Effective != "opaque" {
		t.Fatalf("missing opaque fallback %v", f.Material)
	}
	o.timeMS = 0
	_, b := draw()
	if !bytes.Equal(a, b) {
		t.Fatal("clock still active with reduced motion")
	}
	o.compact, o.width, o.height, o.scale = true, 392, 560, 1.5
	o.mode = "dark"
	for _, scene := range []string{"history", "settings", "menu", "dialog"} {
		o.scene = scene
		f, _ := draw()
		if f.Layout != "narrow" || f.Columns > 1 || len(f.Elements) == 0 {
			t.Fatalf("%s not reflowed %+v", scene, f.Layout)
		}
		if scene == "menu" {
			found := false
			for _, e := range f.Elements {
				if e.Role == "menuItem" {
					found = true
				}
			}
			if !found {
				t.Fatal("menu missing at fractional scale")
			}
		}
	}
}

func TestThemePreviewInspector(t *testing.T) {
	frame := &authorFrame{sampleFrame: sampleFrame{Width: 800, Height: 600, Elements: []sampleElement{
		{Name: "one", Role: "card", Bounds: ui.Rect{X: 0, Y: 0, W: 760, H: 200}},
		{Name: "edit", Role: "button", State: []string{"hover"}, Bounds: ui.Rect{X: 120, Y: 20, W: 40, H: 36}},
		{Name: "glyph", Role: "text", Bounds: ui.Rect{X: 130, Y: 30, W: 16, H: 16}},
	}}}
	box := ui.Size{Width: 400, Height: 400}
	if hit := frame.inspect(70, 70, box); !strings.Contains(hit, "edit") || !strings.Contains(hit, "hover") {
		t.Fatal(hit)
	}
	if hit := frame.inspect(70, 35, box); hit != "" {
		t.Fatal("letterbox hit", hit)
	}
}

func TestThemeVisibilityPausesTheNativeRenderer(t *testing.T) {
	entry, archive := irisProject(t)
	o := sampleOptions{scene: "history", mode: "light", width: 820, height: 470, timeMS: -1}
	sample, err := o.compile(&entry, archive)
	if err != nil {
		t.Fatal(err)
	}
	n, err := sample.window(o, new(sampleFrame))
	if err != nil {
		t.Fatal(err)
	}
	view := ui.NewTester(n.windowContent(), 820, 470)
	view.Advance(460 * time.Millisecond)
	if !view.FrameRequested() {
		t.Fatal("no animation on a visible custom card")
	}
	if r := n.materialInfo.Peek(); r.Status != "supported" || r.Effective != "image-blur" || r.Fallback[3] != 255 {
		t.Fatalf("history material %+v", r)
	}
	n.pauseTheme(true)
	view.Advance(640 * time.Millisecond)
	if view.FrameRequested() {
		t.Fatal("hidden theme kept requesting frames")
	}
	// Reopening invalidates the visible content and resumes the per-window clock.
	n.pauseTheme(false)
	view.MoveTo(ui.Point{X: 365, Y: 200})
	view.Advance(450 * time.Millisecond)
	if !view.FrameRequested() {
		t.Fatal("motion failed to resume")
	}
	view.SetPreferences(ui.Preferences{ReduceMotion: true, ReduceTransparency: true})
	view.Advance(700 * time.Millisecond)
	if r := n.materialInfo.Peek(); r.Status != "fallback" || r.Effective != "opaque" || r.Reason != "accessibility" {
		t.Fatalf("reduced transparency: %+v", r)
	}
	if view.FrameRequested() {
		t.Fatal("reduce motion did not settle")
	}
}

func TestWindowMaterialPerSurfaceAndMode(t *testing.T) {
	for _, id := range []string{"macos", "retro", "liquid-glass", "scifi", "mica", "acrylic", "cove", "folio"} {
		skin, err := compileDesktopTheme(resolveThemePackage(nil, id))
		if err != nil || skin == nil || skin.skin == nil {
			t.Fatal(id, err)
		}
		for _, mode := range []string{"light", "dark"} {
			frame := skin.frame(mode)
			main := frame.Report(nil, mode, ui.Preferences{}, true)
			panel := frame.Report(nil, mode, ui.Preferences{}, false)
			ring := frame.Contour().Report(nil, mode, ui.Preferences{}, false)
			accessible := frame.Report(nil, mode, ui.Preferences{HighContrast: true}, true)
			if main.Requested != skin.skin.Material() || panel.Effective == "image-blur" || ring.Effective != "opaque" || accessible.Effective != "opaque" || main.Fallback[3] != 255 || ring.Fallback[3] != 255 {
				t.Fatalf("%s/%s: %+v %+v %+v %+v", id, mode, main, panel, ring, accessible)
			}
			if id == "liquid-glass" && (main.Effective != "mygo-glass" || panel.Effective == "mygo-glass" || frame.Radius <= 0) {
				t.Fatalf("liquid glass material leaked or missing: %+v %+v", main, panel)
			}
			if id == "cove" && main.Effective != "image-blur" {
				t.Fatal("Cove lost its own diffusion", main)
			}
			if id == "folio" && main.Effective != "opaque" {
				t.Fatal("Folio became transparent")
			}
		}
	}
}
