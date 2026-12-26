package main

import (
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"maps"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/internal/model"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/internal/windowappearance"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-presets/recipes"
)

func sampleSkinWindow(t *testing.T, id, mode, pane, catalog string) *nativeMain {
	t.Helper()
	n := &nativeMain{}
	settings := map[string]string{
		"app.language": "zh", "app.theme": id, "app.color_mode": mode,
		"app.emoji_panel_enabled": "true", "app.window_pinned": "true", "app.deduplicate": "true",
		"app.show_search_box": "true", "app.compact_mode": "false", "app.surface_opacity": "65",
	}
	if pane == "compact" {
		settings["app.compact_mode"] = "true"
	}
	if pane == "settings" || pane == "appearance" {
		section := "clipboard"
		if pane == "appearance" {
			section = "appearance"
		}
		n.showSettings, n.settingsSection = true, section
		n.settingsOpen = map[string]*ui.Signal[bool]{section: ui.NewSignal(true)}
	}
	settings["app.native_themes"] = catalog
	n.configureThemes(id, "", "", catalog)
	if n.importedTheme == nil || n.importedTheme.skin == nil {
		t.Fatalf("did not activate native skin %q", id)
	}
	n.theme, n.mode, n.preferences = id, mode, settings
	n.pinned = true
	texts := []struct {
		source, content string
		tags            []string
	}{
		{"备忘录", "周五 14:30 设计评审\n带上新一轮字体与配色样张。", []string{"工作"}},
		{"Safari", "https://example.org/field-notes/spring", nil},
		{"邮件", "附件已更新，校对后请直接回复本周的排期。", []string{"待办"}},
		{"终端", "git switch -c feature/reader", nil},
		{"日历", "周末去植物园，东门集合。", []string{"生活"}},
		{"地图", "滨江路 18 号 · 二楼阅读室", nil},
		{"备忘录", "一张卡片，一条清晰的记录。", nil},
	}
	rows := make([]protocol.DesktopEntry, 0, len(texts))
	for i, item := range texts {
		ts := time.Date(2026, 5, 18, 16, 38-i*4, 0, 0, time.Local)
		rows = append(rows, protocol.DesktopEntry{Id: int64(i + 1), SourceApp: item.source, ContentType: "text",
			Preview: item.content, Content: item.content, Timestamp: ts.UnixMilli(), Tags: append([]string{}, item.tags...), IsPinned: i == 0})
	}
	setHistoryRows(&n.history, rows, uint64(len(rows)))
	n.history.SelectIndex(1)
	if pane == "wallpaper" {
		n.preferences[backgroundSetting] = "fixture.png"
		n.preferences["app.custom_background_opacity"] = "100"
		setHistoryInstance(&n.history, "theme-preview")
		n.background = nativeBackground{key: n.backgroundKey(n.history.State()), bitmap: previewWallpaper()}
	}
	return n
}

// A local color field with crisp contours. It exercises the same backdrop as
// a user's wallpaper without reading files or capturing the real desktop.
func previewWallpaper() *ui.Bitmap {
	img := image.NewRGBA(image.Rect(0, 0, 420, 610))
	for y := range img.Rect.Dy() {
		for x := range img.Rect.Dx() {
			u, v := float64(x)/420, float64(y)/610
			wave := v + 0.16*math.Sin(4*u+2*v) - 0.18*u
			var c color.RGBA
			switch {
			case math.Hypot(u-0.73, (v-0.16)*610/420) < 0.17:
				c = color.RGBA{255, 188, 123, 255}
			case wave < 0.24:
				c = color.RGBA{108, 190, 211, 255}
			case wave < 0.48:
				c = color.RGBA{25, 139, 160, 255}
			case wave < 0.63:
				c = color.RGBA{108, 209, 186, 255}
			case wave < 0.72:
				c = color.RGBA{253, 217, 165, 255}
			default:
				c = color.RGBA{42, 106, 137, 255}
			}
			img.SetRGBA(x, y, c)
		}
	}
	return ui.NewBitmap(img)
}

func saveSkinView(t *testing.T, path, name string, frame image.Image) {
	t.Helper()
	if err := os.MkdirAll(path, 0755); err != nil {
		t.Fatal(err)
	}
	file, err := os.OpenFile(filepath.Join(path, name+".png"), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0644)
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(file, frame); err != nil {
		file.Close()
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
}

// The app needs offline snapshots for Rust and Tauri. Compare their decoded
// values with the pinned Go module so that a dependency bump cannot silently
// leave the other frontends on an older design.
func TestNativeThemeSnapshotsMatchPresets(t *testing.T) {
	decode := func(raw []byte) map[string]any {
		t.Helper()
		var value map[string]any
		if err := json.Unmarshal(raw, &value); err != nil {
			t.Fatal(err)
		}
		return value
	}
	ids, skins := recipes.IDs(), recipes.SkinIDs()
	if len(ids) != 8 || !slices.Equal(ids, skins) || len(model.BuiltinThemes()) != len(ids) {
		t.Fatal("the app and renderer must offer eight exportable skins")
	}
	for _, choice := range model.BuiltinThemes() {
		id := choice.ID
		if !slices.Contains(ids, id) {
			t.Fatalf("%s is missing from the pinned Deziro UI presets", id)
		}
		raw := model.NativeBuiltinPackage(id)
		if (raw != "") != slices.Contains(skins, id) {
			t.Fatalf("%s has a different Native skin in the app and the pinned presets", id)
		}
		if raw == "" {
			continue
		}
		source, err := recipes.Read(id)
		if err != nil {
			t.Fatal(err)
		}
		skin, err := recipes.ReadSkin(id)
		if err != nil {
			t.Fatal(err)
		}
		want, got := decode(source), decode([]byte(raw))
		// DezirClip distributes the GPLv3 alternative of the original design.
		if want["license"] != "LicenseRef-MITNC-1.0 OR GPL-3.0-only" && want["license"] != "GPL-3.0-only" {
			t.Fatalf("%s needs a license review before synchronization", id)
		}
		want["license"] = "GPL-3.0-only"
		if !reflect.DeepEqual(got["recipe"], want) || !reflect.DeepEqual(got["native"], decode(skin)) {
			t.Fatalf("synchronize %s from the pinned Native modules with scripts/generate-surface-tokens.mjs --refresh", id)
		}
	}
}

func TestCoveSurfaceGeometryAndPreview(t *testing.T) {
	entry := resolveThemePackage(nil, "cove")
	raw, err := json.Marshal([]*protocol.DesktopThemePackage{entry})
	if err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{"light", "dark"} {
		for _, selection := range []string{"cove", "custom:cove"} {
			n := sampleSkinWindow(t, selection, mode, "compact", string(raw))
			f := n.windowFrame()
			if f.WindowsBackdrop() != windowappearance.Blur || f.Radius != 16 || f.Sigma != 15 {
				t.Fatalf("%s %s was routed to %q, radius %g, sigma %g", selection, mode, f.Kind, f.Radius, f.Sigma)
			}
			a := n.previewAppearance()
			popup := resolveNativeSurfaceAppearance(n.preferences, mode == "dark")
			if !a.Frame.SameGeometry(f) || !popup.frame.SameGeometry(f) ||
				a.Palette.Tokens.Radius != int(f.Radius) || popup.quickPaste.Tokens.Radius != int(f.Radius) {
				t.Fatalf("%s preview and picker disagree with the window", selection)
			}
			// Pinning crosses a JSON channel. Keep the material key, then
			// restore the paint from the resident's validated theme.
			wire, err := json.Marshal(a)
			if err != nil {
				t.Fatal(err)
			}
			var pin pinnedPreview
			if err = json.Unmarshal(wire, &pin.ticket.Appearance); err != nil || pin.ticket.Appearance.Kind != f.Kind {
				t.Fatalf("missing preview material: %v", err)
			}
			pin.applyAppearance(popup)
			if !pin.ticket.Appearance.Frame.SameGeometry(f) {
				t.Fatal("pinning lost the window contour")
			}
			view := ui.NewTester(func() {
				pin.ticket.Appearance.panel(ui.Current()).Children(func() { ui.Text("Preview") })
			}, 314, 129)
			image := view.Image()
			for _, x := range []int{0, 313} {
				for _, y := range []int{0, 128} {
					if pixel := image.RGBAAt(x, y); pixel.A != 0 {
						t.Fatalf("preview leaked a background at (%d, %d): %v", x, y, pixel)
					}
				}
			}
			if image.RGBAAt(157, 65).A == 0 {
				t.Fatal("preview has no surface")
			}
		}
	}
	n := sampleSkinWindow(t, "cove", "light", "history", "")
	for _, id := range []string{"acrylic", "cove"} {
		before := n.windowFrame()
		next := maps.Clone(n.preferences)
		next["app.theme"] = id
		n.applyViewSettings(next)
		want := "acrylic"
		if id == "cove" {
			want = windowappearance.Blur
		}
		if n.windowFrame().WindowsBackdrop() != want || before.SameGeometry(n.windowFrame()) {
			t.Fatalf("switching to %q did not replace the previous material", id)
		}
	}
}

// The title is authored by the toolbar. Retro uses an all-caps wordmark.
func skinHeader(n *nativeMain, view *ui.Tester) bool {
	look, err := n.importedTheme.skin.Appearance(n.mode)
	if err != nil {
		return false
	}
	if look.Toolbar().Title.Uppercase {
		return view.HasText("DEZIRCLIP")
	}
	return view.HasText("DezirClip")
}

func TestNativeSkinPackages(t *testing.T) {
	for _, choice := range model.BuiltinThemes() {
		raw := model.NativeBuiltinPackage(choice.ID)
		if raw == "" {
			continue
		}
		entry := resolveThemePackage(nil, choice.ID)
		if entry == nil {
			t.Fatalf("%s missing", choice.ID)
		}
		active, err := compileDesktopTheme(entry)
		if err != nil || active.skin == nil {
			t.Fatalf("%s: %v", choice.ID, err)
		}
		body, _ := json.Marshal([]protocol.DesktopThemePackage{*entry})
		for _, mode := range []string{"light", "dark"} {
			a := resolveNativeSurfaceAppearance(map[string]string{"app.theme": choice.ID, "app.color_mode": mode}, false)
			b := resolveNativeSurfaceAppearance(map[string]string{"app.theme": "custom:" + choice.ID, "app.color_mode": mode, "app.native_themes": string(body)}, false)
			if a.pickerKit == nil || a.recipeDigest != b.recipeDigest || !a.frame.SameGeometry(b.frame) || a.quickPaste.Tokens.Background != b.quickPaste.Tokens.Background || !a.preview.Valid() {
				t.Fatalf("%s/%s: bundled and imported windows disagree", choice.ID, mode)
			}
			for _, pane := range []string{"history", "settings"} {
				n := sampleSkinWindow(t, choice.ID, mode, pane, "")
				view := ui.NewTester(n.windowContent(), 420, 610)
				view.Advance(350 * time.Millisecond)
				if view.Image().RGBAAt(200, 100).A == 0 {
					t.Fatalf("empty %s/%s/%s", choice.ID, mode, pane)
				}
				if pane == "history" && !skinHeader(n, view) {
					t.Fatalf("no header for %s/%s", choice.ID, mode)
				}
			}
		}
	}
}

func TestNativeSkinBackdrop(t *testing.T) {
	for _, id := range recipes.SkinIDs() {
		for _, mode := range []string{"light", "dark"} {
			n := sampleSkinWindow(t, id, mode, "wallpaper", "")
			view := ui.NewTester(n.windowContent(), 420, 610)
			view.Advance(350 * time.Millisecond)
			before := view.Image().RGBAAt(5, 152)
			view.SetPreferences(ui.Preferences{ReduceTransparency: true})
			view.Advance(350 * time.Millisecond)
			after := view.Image().RGBAAt(5, 152)
			if before.A != 255 || after.A != 255 || (before != after) != (n.importedTheme.skin.Material() != "opaque") {
				t.Fatalf("%s/%s artwork=%v reduced=%v", id, mode, before, after)
			}
		}
	}
}

// The first frame can be mounted before the Host returns saved appearance
// settings. An existing MaterialFunc must survive the second surface value,
// even for an opaque theme or a change in session alone.
func TestNativeSkinResumesWithSavedOpacity(t *testing.T) {
	for _, id := range recipes.SkinIDs() {
		body, err := json.Marshal([]protocol.DesktopThemePackage{*resolveThemePackage(nil, id)})
		if err != nil {
			t.Fatal(err)
		}
		for _, selection := range []string{id, "custom:" + id} {
			t.Run(selection, func(t *testing.T) {
				n := sampleSkinWindow(t, selection, "light", "compact", string(body))
				n.preferences["app.show_search_box"] = "false"
				n.preferences["app.show_app_border"] = "false"
				view := ui.NewTester(n.windowContent(), 448, 551)
				view.Advance(350 * time.Millisecond)
				for _, pct := range []int{39, 0, 100, 65, 39} {
					next := maps.Clone(n.preferences)
					next["app.surface_opacity"] = strconv.Itoa(pct)
					n.applyViewSettings(next)
					n.syncNativeView()
					view.Advance(350 * time.Millisecond)
					if n.controlSurfaceOpacity() != pct || !skinHeader(n, view) {
						t.Fatalf("main window unavailable after loading %d%% opacity", pct)
					}
				}
				setHistoryInstance(&n.history, "new-session")
				n.syncNativeView()
				view.Advance(350 * time.Millisecond)
				if !skinHeader(n, view) {
					t.Fatal("window unavailable after a session change")
				}
			})
		}
	}
}

func TestNativeCoveOpacityDragRepaintsWindow(t *testing.T) {
	n := sampleSkinWindow(t, "cove", "light", "appearance", "")
	// Local artwork also exposes the slider without a system compositor.
	n.preferences[backgroundSetting] = "fixture.png"
	n.preferences["app.custom_background_opacity"] = "100"
	n.preferences["app.preview_opacity"] = "86"
	setHistoryInstance(&n.history, "theme-preview")
	n.background = nativeBackground{key: n.backgroundKey(n.history.State()), bitmap: previewWallpaper()}
	view := ui.NewTester(n.windowContent(), 440, 1800)
	view.Advance(500 * time.Millisecond)
	label, ok := view.Find(n.text("surface_opacity"))
	if !ok {
		t.Fatal("missing surface opacity slider")
	}
	y := label.Y + label.H + 8
	view.Press(ui.Point{X: 170, Y: y}, 0)
	view.MoveTo(ui.Point{X: 110, Y: y})
	view.Advance(350 * time.Millisecond)
	low, before := n.controlSurfaceOpacity(), view.Image().RGBAAt(5, 152)
	view.MoveTo(ui.Point{X: 334, Y: y})
	view.Advance(350 * time.Millisecond)
	high, after := n.controlSurfaceOpacity(), view.Image().RGBAAt(5, 152)
	view.Release(ui.Point{X: 334, Y: y})
	if low >= 65 || high <= 65 || before == after {
		t.Fatalf("drag did not repaint the backdrop: %d%% %v to %d%% %v", low, before, high, after)
	}
	if n.preferences["app.preview_opacity"] != "86" {
		t.Fatal("surface drag changed preview opacity")
	}
}

func TestNativeSkinLiveSelection(t *testing.T) {
	n := sampleSkinWindow(t, "cove", "light", "history", "")
	view := ui.NewTester(n.windowContent(), 420, 610)
	paint := func() color.RGBA {
		n.syncNativeView()
		view.Advance(400 * time.Millisecond)
		return view.Image().RGBAAt(5, 152)
	}
	first := paint()
	for _, id := range []string{"folio", "cove"} {
		next := maps.Clone(n.preferences)
		next["app.theme"] = id
		if !nativePopupStyleChanged(n.preferences, next) {
			t.Fatalf("popup missed selection of %s", id)
		}
		n.applyViewSettings(next)
		if n.importedTheme == nil || n.importedTheme.skin == nil || (paint() == first) != (id == "cove") {
			t.Fatalf("window did not apply %q to its existing view", id)
		}
	}
	entry := *resolveThemePackage(nil, "cove")
	change := func(shape string) map[string]string {
		var style map[string]any
		if err := json.Unmarshal(*entry.Native, &style); err != nil {
			t.Fatal(err)
		}
		style["controls"].(map[string]any)["search"] = shape
		raw, err := json.Marshal(style)
		if err != nil {
			t.Fatal(err)
		}
		data := json.RawMessage(raw)
		copy := entry
		copy.Native = &data
		catalog, err := json.Marshal([]protocol.DesktopThemePackage{copy})
		if err != nil {
			t.Fatal(err)
		}
		next := maps.Clone(n.preferences)
		next["app.theme"] = "custom:cove"
		next["app.native_themes"] = string(catalog)
		return next
	}
	n.applyViewSettings(change("capsule"))
	paint()
	before := view.Image().RGBAAt(24, 63)
	active := n.importedTheme
	edited := change("underline")
	if !nativePopupStyleChanged(n.preferences, edited) || resolveNativeSurfaceAppearance(n.preferences, false).recipeDigest == resolveNativeSurfaceAppearance(edited, false).recipeDigest {
		t.Fatal("resident windows reused a stale skin under the same ID")
	}
	n.applyViewSettings(edited)
	paint()
	if active == n.importedTheme || before == view.Image().RGBAAt(24, 63) {
		t.Fatal("new search geometry did not replace the live control")
	}
	n.applyViewSettings(change("unknown-shape"))
	if !n.themeUnavailable() || n.themeBase() != model.DefaultBuiltinTheme || resolveNativeSurfaceAppearance(n.preferences, false).frame.Kind != n.themeBase() {
		t.Fatal("the main window and resident surfaces must agree on the fallback")
	}
}

func TestNativeSkinTransparencyPreference(t *testing.T) {
	n := sampleSkinWindow(t, "cove", "light", "appearance", "")
	view := ui.NewTester(n.windowContent(), 420, 720)
	view.SetPreferences(ui.Preferences{ReduceTransparency: true})
	view.Advance(350 * time.Millisecond)
	if !view.HasText(n.text("native_theme_solid_fallback")) || view.HasText(n.text("surface_opacity")) {
		t.Fatal("an unavailable material should explain the fallback instead of showing a dead slider")
	}
}

// The developer preview supplies the private snapshot validated by dzc.
// Only fixed filenames are derived here, never paths from the document.
func TestNativeThemePreview(t *testing.T) {
	source, dir := os.Getenv("DZC_THEME_PREVIEW_SOURCE"), os.Getenv("DZC_THEME_PREVIEW_DIR")
	if source == "" {
		return
	}
	if dir == "" {
		t.Fatal("missing preview directory")
	}
	data, err := os.ReadFile(source)
	if err != nil {
		t.Fatal(err)
	}
	var entry protocol.DesktopThemePackage
	if err := json.Unmarshal(data, &entry); err != nil {
		t.Fatal(err)
	}
	active, err := compileDesktopTheme(&entry)
	if err != nil || active == nil || active.skin == nil {
		t.Fatalf("expected a native theme: %v", err)
	}
	panes := []string{"history", "compact", "settings", "appearance"}
	if active.skin.Material() != "opaque" {
		panes = append(panes, "wallpaper")
	}
	for _, mode := range []string{"light", "dark"} {
		for _, pane := range panes {
			n := sampleSkinWindow(t, "custom:"+entry.Id, mode, pane, "["+string(data)+"]")
			view := ui.NewTester(n.windowContent(), 420, 610)
			view.Advance(350 * time.Millisecond)
			saveSkinView(t, dir, mode+"-"+pane, view.Image())
		}
	}
}
