package main

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"image"
	"image/draw"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/skinlayout"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/controls"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/paint"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/theme"
)

// Exercise the same recipe, artwork and layout as the portable example.
// No installed theme, running host or private history is needed.
func airpostFixture(t *testing.T, pane, mode string, width, height int) (*nativeMain, *ui.Tester) {
	t.Helper()
	dir := filepath.Join("..", "..", "..", "..", "design", "airpost-express")
	read := func(file string) []byte {
		t.Helper()
		data, err := os.ReadFile(filepath.Join(dir, file))
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	var entry protocol.DesktopThemePackage
	if err := json.Unmarshal(read("theme.json"), &entry); err != nil {
		t.Fatal(err)
	}
	layout := json.RawMessage(read("layout.json"))
	entry.Layout = &layout
	artwork, err := os.ReadDir(filepath.Join(dir, "assets"))
	if err != nil {
		t.Fatal(err)
	}
	icons := make(map[string]*ui.SVG)
	for _, item := range artwork {
		name := item.Name()
		if strings.HasSuffix(name, ".svg") {
			icons[strings.TrimSuffix(name, ".svg")] = ui.MustParseSVG(read(filepath.Join("assets", name)))
		}
	}
	active, err := compileDesktopThemeWithOptions(&entry, paint.Options{Resolve: func(id string) (paint.Resource, error) {
		if icons[id] == nil {
			t.Fatalf("missing artwork %q", id)
		}
		return paint.Resource{Icon: icons[id]}, nil
	}})
	if err != nil {
		t.Fatal(err)
	}
	sample := sampleTheme{entry: &entry, active: active}
	n, err := sample.window(sampleOptions{width: width, height: height, language: "zh", scene: pane, mode: mode, compact: true}, &sampleFrame{})
	if err != nil {
		t.Fatal(err)
	}
	if !n.ruledLayout() {
		t.Fatal("the example lost its indexed presentation")
	}
	n.cardTagColors = map[string]string{}
	if pane == "history" {
		n.session = t.Context()
	}
	n.settingsOpen = nil
	if pane == "settings" {
		n.settingsSection = "general"
	}
	tester := ui.NewTester(n.windowContent(), float32(width), float32(height))
	tester.Advance(time.Second)
	return n, tester
}

// Rebuilding a compact card to drop the old height cap must not let
// the user's code font override an explicit skin body font. Exercise the
// generic text card as well as the single-line ticket.
func TestRuledCardKeepsSkinTypography(t *testing.T) {
	for _, indexed := range []bool{false, true} {
		render := func(mono string) *image.RGBA {
			t.Helper()
			n, _ := airpostFixture(t, "history", "light", 880, 640)
			n.importedTheme.ruled = indexed
			n.preferences[protocol.SettingFontMono] = mono
			const text = "Airpost 11 · iii WWW 0123"
			setHistoryRows(&n.history, []protocol.DesktopEntry{{Id: 1, Content: text, Preview: text, ContentType: "text", SourceApp: "Notes", Tags: []string{}}})
			v := ui.NewTester(n.windowContent(), 880, 640)
			v.Advance(time.Second)
			r, ok := v.Find(text)
			if !ok || r.H < 10 || r.W < 50 {
				t.Fatalf("missing body text: %v", r)
			}
			src := v.Image()
			rect := image.Rect(int(r.X), int(r.Y), int(r.X+r.W), int(r.Y+r.H))
			crop := image.NewRGBA(image.Rect(0, 0, rect.Dx(), rect.Dy()))
			draw.Draw(crop, crop.Bounds(), src, rect.Min, draw.Src)
			return crop
		}
		if !reflect.DeepEqual(render("monospace"), render("sans-serif")) {
			t.Fatalf("host code font replaced the theme body font, indexed=%v", indexed)
		}
	}
}

func TestRuledCompactCardKeepsActionsOffText(t *testing.T) {
	for _, mode := range []string{"light", "dark"} {
		t.Run(mode, func(t *testing.T) {
			n, v := airpostFixture(t, "history", mode, 370, 640)
			row := n.history.Row(0)
			body, ok := v.Find(strings.Join(strings.Fields(row.Content), " "))
			if !ok || !v.HasText("01") || !v.HasText("07") || n.gridColumns != 1 {
				t.Fatalf("missing compact entries: %t %v in %d columns", ok, body, n.gridColumns)
			}
			actionLabel := n.text("native_edit_tags")
			v.MoveTo(body.Center())
			v.Advance(time.Second)
			action, ok := v.AccessByRole(ui.RoleButton, actionLabel)
			if !ok || action.Offscreen || action.Bounds.Y < body.Y+body.H-1 || action.Bounds.X+action.Bounds.W > 370 {
				t.Fatalf("compact action overlaps text or is inaccessible: %v %v", body, action)
			}
			v.MoveTo(ui.Point{X: 42, Y: 15})
			v.Advance(time.Second)
			if a, ok := v.AccessByRole(ui.RoleButton, actionLabel); ok && !a.Offscreen {
				t.Fatal("card controls stayed visible after pointer exit")
			}
			v.Resize(1140, 640)
			v.Advance(time.Second)
			if !v.HasText("01") || !v.HasText("07") || n.gridColumns != 3 || n.history.SelectedIndex() != 1 {
				t.Fatal("compact grid lost indices or selection")
			}
			n.applySavedSetting(skinlayout.Setting, skinlayout.Standard)
			n.syncNativeView()
			v.Advance(time.Second)
			if n.ruledLayout() || n.gridColumns != 1 || n.preferences["app.compact_mode"] != "true" {
				t.Fatal("standard layout did not retain the user's compact preference")
			}
		})
	}
}

func TestRuledSettingsDirectoryReflowsAndScrollsIndependently(t *testing.T) {
	n, v := airpostFixture(t, "settings", "light", 946, 556)
	click := func(key string) {
		t.Helper()
		if err := v.Click(n.text(key)); err != nil {
			t.Fatal(err)
		}
		v.Advance(time.Second)
	}
	for _, key := range []string{"clipboard", "appearance", "general", "privacy", "applications", "tools", "data", "about"} {
		if n.settingsPaneVisible(key) || !v.HasText(n.text("settings_directory_"+key)) {
			t.Fatalf("missing category %s or already open", key)
		}
	}
	click("clipboard_settings")
	click("appearance_settings")
	if !n.settingsPaneVisible("appearance") || !n.settingsPaneVisible("clipboard") {
		t.Fatal("opening a page closed the other column")
	}
	v.Scroll(ui.Point{X: 552, Y: 380}, 0, 135)
	v.Advance(time.Second)
	if n.settingsScroll.Y() <= 0 || n.settingsStackScroll.Y() != 0 {
		t.Fatalf("wheel moved wrong column: %v %v", n.settingsStackScroll.Y(), n.settingsScroll.Y())
	}
	click("privacy_settings")
	if !n.settingsPaneVisible("privacy") || n.settingsPaneVisible("appearance") || !n.settingsPaneVisible("clipboard") || n.settingsScroll.Y() != 0 {
		t.Fatal("section switch lost sibling or retained stale offset")
	}
	v.Resize(374, 536)
	v.Advance(time.Second)
	if !n.settingsPaneVisible("clipboard") || !n.settingsPaneVisible("privacy") {
		t.Fatal("open sections lost on reflow")
	}
	click("settings_directory_index")
	if n.settingsPaneVisible("clipboard") || n.settingsPaneVisible("privacy") || !v.HasText(n.text("settings_directory_appearance")) {
		t.Fatal("directory did not return")
	}
	click("appearance_settings")
	if !v.HasText(n.text("theme_manage")) || v.HasText(n.text("theme_export")) {
		t.Fatal("expected folded theme management")
	}
	click("tools_settings")
	if n.settingsPaneVisible("appearance") || !n.settingsPaneVisible("tools") {
		t.Fatal("narrow switcher did not change section")
	}
}

func TestRuledCompactCardDispatchesForHoveredEntry(t *testing.T) {
	n, v := airpostFixture(t, "history", "light", 390, 674)
	target := n.history.Row(2)
	bounds, ok := v.Find(target.Content)
	if !ok {
		t.Fatal("no target card")
	}
	v.MoveTo(bounds.Center())
	v.Advance(250 * time.Millisecond)
	label := n.text("native_edit_tags")
	tags, ok := v.AccessByRole(ui.RoleButton, label)
	if !ok || tags.Disabled || tags.Offscreen {
		t.Fatalf("missing toolbar: %v", tags)
	}
	v.MoveTo(tags.Bounds.Center())
	v.Advance(250 * time.Millisecond)
	if current, ok := v.Find(target.Content); !ok || current != bounds {
		t.Fatalf("card moved on hover from %v to %v", bounds, current)
	}
	v.ClickAt(tags.Bounds.Center())
	if n.tags == nil || n.tags.form.ID() != target.Id || !n.tags.open.Peek() {
		t.Fatal("tag editor did not target the hovered entry")
	}
}

func TestRuledCompactCardActionsKeepKeyboardFocus(t *testing.T) {
	n, v := airpostFixture(t, "history", "dark", 812, 557)
	// Focus the second column. The first column labels the whole list row.
	row := n.history.Row(3)
	if err := v.Focus(row.Content); err != nil {
		t.Fatal(err)
	}
	v.Advance(250 * time.Millisecond)
	label := n.text("native_edit_tags")
	if err := v.Focus(label); err != nil {
		t.Fatal(err)
	}
	v.Advance(250 * time.Millisecond)
	if a, ok := v.AccessByRole(ui.RoleButton, label); !ok || a.Offscreen || !a.Focused {
		t.Fatalf("lost action focus: %v", a)
	}
	v.Key(0, ui.KeyEnter)
	if n.tags == nil || n.tags.form.ID() != row.Id || !n.tags.open.Peek() || n.mutating {
		if n.tags != nil {
			t.Logf("row %d got %d open %v", row.Id, n.tags.form.ID(), n.tags.open.Peek())
		}
		t.Fatalf("Enter on the tag action should open the focused entry (tags %t mutating %t)", n.tags != nil, n.mutating)
	}
	v.Key(0, ui.KeyEscape)
	if n.tags != nil {
		t.Fatal("Escape did not close the tag editor")
	}
}

func TestRuledPickerKeepsSearchCaretInsideField(t *testing.T) {
	n, v := airpostFixture(t, "settings", "light", 414, 610)
	n.session = t.Context()
	n.fontChoices = &nativeFontChoices{}
	if err := v.Click(n.text("appearance_settings")); err != nil {
		t.Fatal(err)
	}
	v.Advance(time.Second)
	field, found := v.AccessByRole(ui.RoleComboBox, n.text("visual_theme"))
	if !found || field.Offscreen {
		t.Fatalf("no theme combobox %v", field)
	}
	v.ClickAt(field.Bounds.Center())
	v.Advance(250 * time.Millisecond)
	v.Type("航邮")
	v.Key(0, ui.KeyHome)
	v.Advance(250 * time.Millisecond)
	caret, active := v.TextCaret()
	if dx := caret.X - field.Bounds.X; !active || dx < 7 || dx > 14 {
		t.Fatalf("expected inset search caret, got %v active=%t field=%v", caret, active, field.Bounds)
	}
	v.Key(0, ui.KeyEscape)
	if !v.HasText(n.importedThemes[0].Name) {
		t.Fatal("Escape did not restore selected name")
	}
}

// The focused list normally inverts an entire row. Check the actual card
// bodies (excluding number, metadata and border), including the other
// entries in a selected grid row, with room for font antialiasing.
func TestRuledFocusedListKeepsSelectedCardInk(t *testing.T) {
	for _, mode := range []string{"light", "dark"} {
		t.Run(mode, func(t *testing.T) {
			n, v := airpostFixture(t, "history", mode, 410, 620)
			const scale = 1.5
			v.SetScale(scale)
			kit, ok := n.builtinRecipeKit()
			if !ok {
				t.Fatal("missing compiled recipe")
			}
			for _, width := range []int{410, 1140} {
				v.Resize(float32(width), 620)
				v.Advance(time.Second)
				n.list.List.Focus()
				v.Advance(time.Second)
				if !n.list.List.FocusWithin() || n.history.SelectedIndex() != 1 {
					t.Fatal("missing focused selection")
				}
				img := v.Image()
				for i := range max(2, n.gridColumns) {
					row := n.history.Row(i)
					r, found := v.Find(strings.Join(strings.Fields(row.Content), " "))
					if !found {
						t.Fatalf("missing card %d at width %d", i, width)
					}
					want := kit.DesktopPaint("card", theme.WidgetStyle{}, controls.DesktopState{Selected: i == 1}).Text
					area := ui.Rect{X: r.X + 65, Y: r.Y + 5, W: min(r.W-73, 173), H: 15}
					requireAirpostInk(t, img, scale, area, want)
				}
			}
		})
	}
}

func TestRuledThemeManagerUsesDangerInk(t *testing.T) {
	for _, mode := range []string{"light", "dark"} {
		t.Run(mode, func(t *testing.T) {
			n, v := airpostFixture(t, "settings", mode, 414, 688)
			n.session = t.Context()
			n.fontChoices = &nativeFontChoices{}
			const scale = 1.5
			v.SetScale(scale)
			for _, key := range []string{"appearance_settings", "theme_manage"} {
				if err := v.Click(n.text(key)); err != nil {
					t.Fatal(err)
				}
				v.Advance(time.Second)
			}
			button, ok := v.AccessByRole(ui.RoleButton, n.text("theme_delete"))
			if !ok || button.Offscreen {
				t.Fatal("missing remove action")
			}
			kit, ok := n.builtinRecipeKit()
			if !ok {
				t.Fatal("missing compiled recipe")
			}
			var want [4]uint8
			ui.NewTester(func() {
				c := kit.Theme(ui.Current()).Danger
				want = [4]uint8{c.R, c.G, c.B, c.A}
			}, 64, 48).Frame()
			r := button.Bounds
			area := ui.Rect{X: r.X + 2, Y: r.Y + 2, W: r.W - 4, H: r.H - 4}
			requireAirpostInk(t, v.Image(), scale, area, want)
		})
	}
}

// A few opaque or near-opaque strokes suffice on different font renderers.
func requireAirpostInk(t *testing.T, img *image.RGBA, scale float32, area ui.Rect, want [4]uint8) {
	t.Helper()
	near := func(a, b uint8) bool { return int(max(a, b))-int(min(a, b)) <= 18 }
	pixels := 0
	for y := int(area.Y * scale); y < int((area.Y+area.H)*scale); y++ {
		for x := int(area.X * scale); x < int((area.X+area.W)*scale); x++ {
			p := img.RGBAAt(x, y)
			if near(p.R, want[0]) && near(p.G, want[1]) && near(p.B, want[2]) {
				pixels++
			}
		}
	}
	if pixels < 6 {
		t.Fatalf("expected ink %v in area %v, got %d pixels", want, area, pixels)
	}
}

// The copy linked in the release notes must stay in sync with the source
// used by the UI tests. Packing normalizes the JSON object key order.
func TestAirpostDownloadMatchesExample(t *testing.T) {
	design := filepath.Join("..", "..", "..", "..", "design")
	archive, err := zip.OpenReader(filepath.Join(design, "Airpost-Express.dzctheme"))
	if err != nil {
		t.Fatal(err)
	}
	defer archive.Close()
	dir := os.DirFS(filepath.Join(design, "airpost-express"))
	files := 0
	err = fs.WalkDir(dir, ".", func(name string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		files++
		want, err := fs.ReadFile(dir, name)
		if err != nil {
			return err
		}
		got, err := fs.ReadFile(&archive.Reader, name)
		if err != nil {
			return err
		}
		if strings.HasSuffix(name, ".json") {
			var a, b any
			if json.Unmarshal(want, &a) == nil && json.Unmarshal(got, &b) == nil && reflect.DeepEqual(a, b) {
				return nil
			}
		} else if bytes.Equal(want, got) {
			return nil
		}
		t.Errorf("%s differs: repack design/airpost-express with dzc theme pack", name)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fs.Stat(&archive.Reader, "manifest.json"); err != nil || len(archive.File) != files+1 {
		t.Fatal("expected a manifest and exactly the source files")
	}
}
