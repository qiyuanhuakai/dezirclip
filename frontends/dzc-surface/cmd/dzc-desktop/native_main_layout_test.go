package main

import (
	"encoding/json"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/skinlayout"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/themefile"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func sampleIris(t *testing.T) protocol.DesktopThemePackage {
	t.Helper()
	design := filepath.Join("..", "..", "..", "..", "design")
	theme, err := os.ReadFile(filepath.Join(design, "themes", "iris.theme.json"))
	if err != nil {
		t.Fatal(err)
	}
	layout, err := os.ReadFile(filepath.Join(design, "iris", "layout.json"))
	if err != nil {
		t.Fatal(err)
	}
	var entry protocol.DesktopThemePackage
	if err = json.Unmarshal(theme, &entry); err != nil {
		t.Fatal(err)
	}
	raw := json.RawMessage(layout)
	entry.Layout = &raw
	return entry
}

func layoutWindow(t *testing.T, pane string) *nativeMain {
	t.Helper()
	entry := sampleIris(t)
	data, err := json.Marshal([]protocol.DesktopThemePackage{entry})
	if err != nil {
		t.Fatal(err)
	}
	n := sampleSkinWindow(t, "custom:iris", "light", pane, string(data))
	if n.activeLayout() != nil {
		t.Fatal("installing a skin must not opt in to a custom layout")
	}
	n.preferences[skinlayout.Setting] = n.theme
	if n.activeLayout() == nil {
		t.Fatal("missing selected layout")
	}
	return n
}

func TestRoundedLayoutPreservesNativeResizeBorders(t *testing.T) {
	n := layoutWindow(t, "history")
	layout := n.activeLayout()
	layout.Window = &skinlayout.Shape{Kind: "rounded", Radius: 15}
	if n.mainInputShape() != nil || n.windowFrame().Radius != 15 {
		t.Fatal("rounded chrome must clip the paint without masking native resize borders")
	}
	v := ui.NewTester(n.windowContent(), 440, 600)
	for _, scale := range []float32{1, 1.25, 2} {
		v.SetScale(scale)
		v.Advance(time.Second)
		img := v.Image()
		w, h := img.Bounds().Dx(), img.Bounds().Dy()
		for _, corner := range [][2]int{{1, 1}, {1, h - 2}, {w - 2, 1}, {w - 2, h - 2}} {
			if img.RGBAAt(corner[0], corner[1]).A != 0 {
				t.Fatalf("visual clipping lost at %v, scale %v", corner, scale)
			}
		}
	}
	layout.Window = &skinlayout.Shape{Kind: "path"}
	if n.mainInputShape() != layout.Window {
		t.Fatal("a freeform window must keep its input contour")
	}
	layout.Window = nil
	if n.mainInputShape() != nil {
		t.Fatal("standard window must reset the input region")
	}
}

func TestNativeLayoutReflowsHistory(t *testing.T) {
	n := layoutWindow(t, "history")
	var rows []protocol.DesktopEntry
	for i := range 100 {
		origin := n.history.Row(i % 7)
		origin.Id = int64(i + 1)
		rows = append(rows, origin)
	}
	setHistoryRows(&n.history, rows, 100)
	n.history.SelectIndex(22)
	v := ui.NewTester(n.windowContent(), 1050, 640)
	v.Advance(time.Second)
	if n.gridColumns != 3 || n.list.List == nil || n.list.List.ContentHeight() <= 0 {
		t.Fatalf("grid not mounted (%d)", n.gridColumns)
	}
	n.list.List.ScrollTo(7, style.Start)
	n.list.List.Focus()
	v.Advance(time.Second)
	first, _ := n.list.List.Visible()
	if first < 2 {
		t.Fatalf("grid did not scroll, first %d", first)
	}
	wanted := n.history.IDAt(first * 3)
	v.Resize(405, 640)
	v.Advance(time.Second)
	start, end := n.list.List.Visible()
	if n.gridColumns != 1 || n.history.SelectedIndex() != 22 {
		t.Fatalf("lost selection %d columns %d", n.history.SelectedIndex(), n.gridColumns)
	}
	if start > int(wanted)-1 || end <= int(wanted)-1 {
		t.Fatalf("narrow list lost item %d, visible %d–%d", wanted, start, end)
	}
	if !n.list.List.FocusWithin() {
		t.Fatal("logical focus did not return to the new list")
	}
	if _, ok := v.Find(n.text("layout_more")); !ok {
		t.Fatal("hidden commands are not reachable")
	}
	if err := v.Click(n.text("layout_more")); err != nil {
		t.Fatal(err)
	}
	v.Advance(250 * time.Millisecond)
	if !n.menuActive() || !v.HasText(n.text("clear_history")) {
		t.Fatalf("overflow commands unavailable: %v", v.Texts())
	}
	v.Key(0, ui.KeyEscape)
	v.Advance(250 * time.Millisecond)
	if n.menuActive() {
		t.Fatal("escape did not close the menu")
	}
	v.Resize(1040, 640)
	v.Advance(time.Second)
	if n.gridColumns != 3 || n.history.SelectedIndex() != 22 {
		t.Fatal("returning to wide format changed selection")
	}
}

func TestNativeLayoutRetainsFieldEdit(t *testing.T) {
	for _, mode := range []string{"columns", "rail"} {
		t.Run(mode, func(t *testing.T) { checkLayoutFieldEdit(t, mode) })
	}
}

func checkLayoutFieldEdit(t *testing.T, mode string) {
	t.Helper()
	n := layoutWindow(t, "settings")
	n.activeLayout().Wide.Settings.Mode = mode
	n.settingsSection = "general"
	n.settingsOpen = map[string]*ui.Signal[bool]{"general": ui.NewSignal(true)}
	n.preferences["app.idle_destroy_enabled"] = "true"
	n.preferences["app.idle_destroy_seconds"] = "30"
	v := ui.NewTester(n.windowContent(), 980, 760)
	v.Advance(time.Second)
	label := n.text("idle_destroy_seconds")
	field, found := v.AccessByRole(ui.RoleTextField, label)
	if !found {
		t.Fatalf("missing duration field %q", label)
	}
	if field.Offscreen || field.Bounds.Y > 610 {
		scroll := n.settingsStackScroll
		if mode == "rail" {
			scroll = n.settingsScroll
		}
		scroll.ScrollTo(0, max(0, field.Bounds.Y-305))
		v.Advance(time.Second)
		field, _ = v.AccessByRole(ui.RoleTextField, label)
	}
	v.ClickAt(field.Bounds.Center())
	v.Advance(100 * time.Millisecond)
	v.Type("71")
	if a, _ := v.AccessByRole(ui.RoleTextField, label); !a.Focused || a.Value != "71" {
		t.Fatalf("cannot prepare the draft: %+v", a)
	}
	for _, width := range []float32{412, 941, 402} {
		v.Resize(width, 640)
		v.Advance(time.Second)
		after, found := v.AccessByRole(ui.RoleTextField, label)
		if !found || after.Value != "71" || !after.Focused || after.Offscreen || n.preferences["app.idle_destroy_seconds"] != "30" {
			t.Fatalf("width %v, expected visible draft without saving: %+v", width, after)
		}
	}
	v.Type("2")
	if a, _ := v.AccessByRole(ui.RoleTextField, label); a.Value != "712" {
		t.Fatalf("field lost caret: %+v", a)
	}
}

func TestNativeLayoutSettingsAndRestore(t *testing.T) {
	n := layoutWindow(t, "appearance")
	v := ui.NewTester(n.windowContent(), 940, 700)
	v.Advance(time.Second)
	if n.settingsWide || !n.settingsPaneVisible("appearance") {
		t.Fatal("columns should preserve expanded sections")
	}
	if !v.HasText(n.text("layout_restore")) || v.HasText(n.text("layout_title")) {
		t.Fatal("only the layout action should be visible before management opens")
	}
	if err := v.Click(n.text("theme_manage")); err != nil {
		t.Fatal(err)
	}
	v.Advance(time.Second)
	if !strings.Contains(strings.Join(v.Texts(), " "), n.text("layout_title")) {
		t.Fatalf("missing layout summary %v", v.Texts())
	}
	for _, width := range []float32{415, 932, 410} {
		v.Resize(width, 660)
		v.Advance(500 * time.Millisecond)
		if !n.settingsPaneVisible("appearance") {
			t.Fatal("lost expanded appearance pane")
		}
	}
	n.applySavedSetting(skinlayout.Setting, skinlayout.Standard)
	n.syncNativeView()
	v.Advance(time.Second)
	if n.theme != "custom:iris" || n.activeLayout() != nil {
		t.Fatal("reset changed skin or retained layout")
	}
}

func TestNativeLayoutMissingResourceNeverPublishes(t *testing.T) {
	var cache selectedResources
	cache.digest = "keep"
	err := cache.prepare(t.Context(), nativeBundle{SHA256: "new", Size: 10, Resources: []themefile.Asset{{Path: "assets/a.png"}}}, func() ([]byte, error) { return []byte("bad"), nil })
	if err == nil || cache.digest != "keep" || cache.pending != "" {
		t.Fatalf("corrupt archive published or leaked pending state: %v", err)
	}
}
