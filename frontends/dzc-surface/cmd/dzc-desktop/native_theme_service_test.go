package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"image"
	"image/png"
	"math/rand"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/internal/desktop/application"
)

func verifyThemeArchives(t *testing.T, cli string, lib *Library, epoch uint64) {
	ctx, cancel := context.WithTimeout(t.Context(), 25*time.Second)
	defer cancel()
	folder := t.TempDir()
	project := filepath.Join(folder, "iris")
	run := func(args ...string) {
		t.Helper()
		if out, err := exec.CommandContext(ctx, cli, args...).CombinedOutput(); err != nil {
			t.Fatalf("dzc %v: %v %s", args, err, out)
		}
	}
	run("theme", "init", "--template", "iris", "--directory", "-o", project)
	// Force multiple authenticated chunks including a partial final chunk.
	pixels := image.NewRGBA(image.Rect(0, 0, 380, 380))
	rng := rand.New(rand.NewSource(451))
	for i := range pixels.Pix {
		pixels.Pix[i] = byte(rng.Uint32())
		if i%4 == 3 {
			pixels.Pix[i] = 255
		}
	}
	var texture bytes.Buffer
	if err := png.Encode(&texture, pixels); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(project, "assets", "grain.png"), texture.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	for _, ext := range []string{".dzctheme", ".dezirotheme"} {
		path := filepath.Join(folder, "source"+ext)
		output := filepath.Join(folder, "export"+ext)
		args := []string{"theme", "pack", project, "-o", path}
		if ext == ".dezirotheme" {
			args = append(args, "--strip-layout")
		}
		run(args...)
		original, err := os.ReadFile(path)
		if err != nil || len(original) < 256<<10 {
			t.Fatalf("package size %d: %v", len(original), err)
		}
		entry, err := lib.ImportTheme(ctx, path, epoch)
		if err != nil || entry.Id != "iris" || (entry.Layout != nil) != (ext == ".dzctheme") {
			t.Fatalf("%s import or layout: %s %v", ext, entry.Id, err)
		}
		b, err := bundleFor(&entry)
		if err != nil {
			t.Fatal(err)
		}
		status, err := lib.Status(ctx)
		if err != nil {
			t.Fatal(err)
		}
		state := status.State
		streamed, err := application.ReadThemePackage(ctx, lib.owner, state, entry.Id, b.SHA256, b.Size)
		if err != nil || !bytes.Equal(streamed, original) {
			t.Fatalf("package stream did not reproduce %s: %v", ext, err)
		}
		invalid := state
		invalid.PrivacyEpoch++
		if data, err := application.ReadThemePackage(ctx, lib.owner, invalid, entry.Id, b.SHA256, b.Size); err == nil || len(data) != 0 {
			t.Fatal("retired permission scope returned content")
		}
		prefs, err := lib.reader().CurrentPreferenceValues(ctx)
		if err != nil || prefs["app.theme"] == "custom:iris" {
			t.Fatalf("import changed active theme: %v", err)
		}
		if err := lib.SetSetting(ctx, "app.theme", "custom:iris", epoch); err != nil {
			t.Fatal(err)
		}
		prefs, err = lib.reader().CurrentPreferenceValues(ctx)
		if err != nil || prefs["app.theme"] != "custom:iris" {
			t.Fatalf("selected theme missing: %v", err)
		}
		_, selected := surfaceThemeSelection(prefs)
		active, err := compileDesktopTheme(selected)
		if err != nil || active == nil || active.skin == nil || (active.layout != nil) != (ext == ".dzctheme") {
			t.Fatalf("selected Native theme did not compile: %v", err)
		}
		if err := lib.ExportTheme(ctx, entry.Id, output, epoch); err != nil {
			t.Fatal(err)
		}
		saved, err := os.ReadFile(output)
		if err != nil || sha256.Sum256(saved) != sha256.Sum256(original) {
			t.Fatalf("exported bytes changed: %v", err)
		}
		if err := lib.RemoveTheme(ctx, entry.Id, epoch); err != nil {
			t.Fatal(err)
		}
		reloaded, err := lib.ImportTheme(ctx, output, epoch)
		if err != nil || !sameThemePaint(&entry, &reloaded) {
			t.Fatalf("re-import of %s changed the drawing recipe or resources: %v", ext, err)
		}
		if err := lib.RemoveTheme(ctx, entry.Id, epoch); err != nil {
			t.Fatal(err)
		}
		_, err = lib.reader().CurrentPreferenceValues(ctx)
		if err != nil {
			t.Fatal(err)
		}
		installedArtwork.Lock()
		retained := installedArtwork.assets != nil
		installedArtwork.Unlock()
		if retained {
			t.Fatal("removed artwork retained by selected cache")
		}
	}
}
