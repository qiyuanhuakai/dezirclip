package quickpaste

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/quickpaste"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/internal/model"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/internal/windowappearance"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/controls"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/theme"
	presets "github.com/qiyuanhuakai/deziro-ui/packages/ui-presets"
)

func TestPanelVisualFixture(t *testing.T) {
	directory := os.Getenv("DZC_VISUAL_DIR")
	if directory == "" {
		t.Skip("visual export directory is not set")
	}
	if err := os.MkdirAll(directory, 0700); err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{"light", "dark"} {
		panel := &Panel{mode: mode, locale: "en", opacity: .85}
		tokens := theme.Select(mode)
		tokens.FontFamilies = []string{"Segoe UI"}
		panel.SetAppearance(theme.Appearance{Mode: mode, Locale: "en", Opacity: .85, Tokens: tokens}, theme.PickerAppearance{Radius: float32(tokens.Radius)}, "", nil, windowappearance.Frame{})
		panel.model.Visible, panel.model.Display, panel.model.Session = true, "visual", "visual"
		panel.model.Selected = 0
		for i, value := range []string{"[image]", "https://github.com/qiyuanhuakai/dezirclip", "A rich text note with formatting and a long readable preview", "Design notes for the native clipboard panel", "A short note"} {
			value := value
			panel.model.Entries = append(panel.model.Entries, protocol.EntrySummary{Id: int64(i + 1), Kind: "text", Preview: &value, SourceApp: "DezirClip", PrivacyVisibility: "ordinary"})
		}
		frame := ui.NewTester(panel.windowContent(), 480, 360).Image()
		file, err := os.Create(filepath.Join(directory, "quickpaste-"+mode+".png"))
		if err != nil {
			t.Fatal(err)
		}
		err = png.Encode(file, frame)
		file.Close()
		if err != nil {
			t.Fatal(err)
		}
	}
}

func TestPanelUsesCurrentPresetAndPreservesReadableOpacity(t *testing.T) {
	panel := &Panel{}
	panel.model.Visible, panel.model.Display = true, "preset"
	tester := ui.NewTester(panel.windowContent(), 560, 440)
	for _, name := range []string{"retro", "mica", "acrylic", "macos", "liquid-glass", "scifi"} {
		for _, mode := range []string{"light", "dark"} {
			for _, opacity := range []float64{0, .65, 1} {
				panel.applyDisplayTheme("en", protocol.SurfaceTheme{Name: &name, Mode: mode, Opacity: opacity})
				tester.Frame()
				frame := tester.Image()
				got := frame.RGBAAt(550, 220)
				wantAlpha := (0.82 + 0.18*opacity) * 255
				if name == windowappearance.LiquidGlass {
					if got.A != uint8(opacity*255+.5) {
						t.Fatalf("glass %s opacity %.2f painted alpha %d", mode, opacity, got.A)
					}
				} else if got.A < 150 || float64(got.A) > wantAlpha+2 {
					t.Fatalf("%s %s opacity %.2f painted alpha %d", name, mode, opacity, got.A)
				}
				if opacity == 1 {
					preset := presets.Select(name, mode)
					tint := preset.SurfaceTint()
					if tint == "" {
						tint = preset.Tokens().Background
					}
					want := style.Hex(tint)
					if got.R != want.R || got.G != want.G || got.B != want.B {
						t.Fatalf("%s %s painted %v, expected the shell tint %v", name, mode, got, want)
					}
				}
				if corner := frame.RGBAAt(0, 0).A; (corner == 0) == (name == "retro") {
					t.Fatalf("%s %s unexpected corner alpha: %d", name, mode, corner)
				}
			}
		}
	}
}

func TestPortablePickerPaintsTheRecipeAndRestoresLegacyCSS(t *testing.T) {
	raw, err := presets.ReadRecipe("macos")
	if err != nil {
		t.Fatal(err)
	}
	var document map[string]any
	if err := json.Unmarshal(raw, &document); err != nil {
		t.Fatal(err)
	}
	mode := document["modes"].(map[string]any)["light"].(map[string]any)
	mode["colors"].(map[string]any)["pickerField"] = "#137f42"
	mode["recipes"].(map[string]any)["field"] = map[string]any{"default": map[string]any{"fill": "pickerField"}}
	raw, err = json.Marshal(document)
	if err != nil {
		t.Fatal(err)
	}
	recipe, err := controls.ReadCompiledTheme(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	kit, err := recipe.Kit("light")
	if err != nil {
		t.Fatal(err)
	}
	legacy := presets.Imported("macos", "light", ":root {--dc-surface-window:#f5e5d8;--dc-surface-input:#443366}")
	appearance := theme.Appearance{Mode: "light", Locale: "en", Opacity: 1, Tokens: legacy.Tokens()}
	p := &Panel{}
	p.model.Visible, p.model.Display, p.model.Session = true, "picker", "picker"
	for i, label := range []string{"First item", "Second item"} {
		p.model.Entries = append(p.model.Entries, protocol.EntrySummary{Id: int64(i + 1), Kind: "text", Preview: &label, PrivacyVisibility: "ordinary"})
	}
	p.SetAppearance(appearance, legacy.Picker(), "", nil, windowappearance.Frame{Kind: "macos"})
	tester := ui.NewTester(p.windowContent(), 560, 440)
	baseline := tester.Image()
	p.SetAppearance(appearance, legacy.Picker(), "", &kit, windowappearance.Frame{Kind: "macos"})
	tester.Frame()
	field, found := tester.Find(p.word("search"))
	if !found || field.W < 500 || !tester.Focused(p.word("search")) {
		t.Fatalf("scoped query missing, too narrow or unfocused: %+v", field)
	}
	if got := tester.Image().RGBAAt(int(field.X+field.W*.75), int(field.Y+field.H*.5)); got.R != 0x13 || got.G != 0x7f || got.B != 0x42 {
		t.Fatalf("scope ignored the authored field fill: %v", got)
	}
	p.SetAppearance(appearance, legacy.Picker(), "", nil, windowappearance.Frame{Kind: "macos"})
	tester.Frame()
	if !bytes.Equal(baseline.Pix, tester.Image().Pix) {
		t.Fatal("leaving the scoped recipe changed the imported CSS appearance")
	}
	p.SetAppearance(appearance, legacy.Picker(), "", &kit, windowappearance.Frame{Kind: "macos"})
	tester.Frame()
	tester.Key(0, ui.KeyDown)
	if p.model.Selected != 1 || !tester.Focused(p.word("search")) {
		t.Fatalf("scoped picker selection lost keyboard focus or selected the wrong row: %d", p.model.Selected)
	}
	tester.Compose("中文", 2)
	if !p.model.Composing || p.model.CanSelect() || p.model.RawQuery != "" {
		t.Fatal("scoped query did not keep uncommitted IME text out of search and selection")
	}
	tester.Key(0, ui.KeyEnter)
	if !p.model.Composing || p.model.PendingAction != "" {
		t.Fatal("Enter during composition acted on a result")
	}
	tester.Compose("", 0)
	tester.Type("query")
	if p.model.Composing || p.model.RawQuery != "query" {
		t.Fatalf("search field did not deliver its query: %q", p.model.RawQuery)
	}
}

func TestPointerSelectionLeavesStationaryPointerOutOfKeyboardNavigation(t *testing.T) {
	p := &Panel{mode: "light", locale: "en", opacity: 1}
	p.model.Visible, p.model.Display, p.model.Session = true, "pointer", "pointer"
	for i, label := range []string{"First item", "Second item", "Third item"} {
		p.model.Entries = append(p.model.Entries, protocol.EntrySummary{Id: int64(i + 1), Kind: "text", Preview: &label, PrivacyVisibility: "ordinary"})
	}
	frame := ui.NewTester(p.windowContent(), 560, 440)
	r, ok := frame.Find("Second item")
	if !ok {
		t.Fatal("missing second row")
	}
	x, y := r.X+r.W/2, r.Y+r.H/2
	frame.MoveTo(ui.Point{X: x, Y: y})
	if p.model.Selected != 1 {
		t.Fatalf("hover selected %d", p.model.Selected)
	}
	frame.Key(0, ui.KeyDown)
	frame.Frame()
	if p.model.Selected != 2 {
		t.Fatalf("stationary pointer overrode keyboard: %d", p.model.Selected)
	}
	frame.MoveTo(ui.Point{X: x + 1, Y: y})
	if p.model.Selected != 1 {
		t.Fatalf("pointer movement did not restore hover selection: %d", p.model.Selected)
	}
	if p.model.PendingAction != "" {
		t.Fatal("hover submitted a paste")
	}
	p.model.PendingAction = "in-flight"
	r, _ = frame.Find("First item")
	frame.MoveTo(ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2})
	if p.model.Selected != 1 {
		t.Fatal("pointer changed the in-flight selection")
	}
}

func TestFirstResultBoundsFollowLayoutAndSingleClick(t *testing.T) {
	// Keep the notice optional even on a Wayland test host.
	t.Setenv("WAYLAND_DISPLAY", "")
	t.Setenv("WAYLAND_SOCKET", "")
	t.Setenv("XDG_SESSION_TYPE", "")
	p := &Panel{mode: "light", locale: "en", opacity: 1, out: make(chan outgoing, 4)}
	p.model.Visible, p.model.Display, p.model.Session = true, "geometry", "geometry"
	p.model.Loading = true
	frame := ui.NewTester(p.windowContent(), 480, 360)
	for i, label := range []string{"First item", "Second item"} {
		p.model.Entries = append(p.model.Entries, protocol.EntrySummary{Id: int64(i + 1), Kind: "text", Preview: &label, PrivacyVisibility: "ordinary"})
	}
	p.model.Loading = false
	p.syncRows()
	if !p.model.CanSelect() || p.FirstResultBounds().H != 0 {
		t.Fatal("results must not be clickable between data delivery and layout")
	}
	frame.Frame()
	first := p.FirstResultBounds()
	p.model.ShowNotice = true
	p.syncStatus()
	frame.Frame()
	moved := p.FirstResultBounds()
	if first.H == 0 || moved.H == 0 || moved.Y <= first.Y {
		t.Fatalf("expected the notice to move the first row: before=%+v after=%+v", first, moved)
	}
	t.Cleanup(func() {
		if p.actionDeadline != nil {
			p.actionDeadline.Stop()
		}
		for len(p.out) > 0 {
			(<-p.out).done <- nil
		}
	})
	frame.ClickAt(moved.Center())
	if len(p.out) != 1 || p.FirstResultBounds().H != 0 {
		t.Fatalf("expected one pending paste, got %d", len(p.out))
	}
	action := <-p.out
	action.done <- nil
	var paste protocol.SurfacePaste
	if err := json.Unmarshal(action.message.Payload, &paste); err != nil || action.message.Type != protocol.SurfaceControlTypePaste || paste.EntryId != 1 {
		t.Fatalf("click missed the first row: %v %+v", err, action.message)
	}
}

func TestSingleClickSubmitsOnceOnRelease(t *testing.T) {
	p := &Panel{mode: "light", locale: "en", opacity: 1, out: make(chan outgoing, 4)}
	p.model.Visible, p.model.Display, p.model.Session = true, "pointer", "pointer"
	for i, label := range []string{"First item", "Second item"} {
		p.model.Entries = append(p.model.Entries, protocol.EntrySummary{Id: int64(i + 1), Kind: "text", Preview: &label, PrivacyVisibility: "ordinary"})
	}
	t.Cleanup(func() {
		if p.actionDeadline != nil {
			p.actionDeadline.Stop()
		}
		for len(p.out) > 0 {
			(<-p.out).done <- nil
		}
	})
	frame := ui.NewTester(p.windowContent(), 560, 440)
	r, ok := frame.Find("Second item")
	if !ok {
		t.Fatal("missing second row")
	}
	x, y := r.X+r.W/2, r.Y+r.H/2
	frame.MoveTo(ui.Point{X: x, Y: y})
	frame.Press(ui.Point{X: x, Y: y}, 0)
	if len(p.out) != 0 {
		t.Fatal("submitted before pointer release")
	}
	frame.Release(ui.Point{X: x, Y: y})
	if len(p.out) != 1 {
		t.Fatalf("single click emitted %d actions", len(p.out))
	}
	action := <-p.out
	action.done <- nil
	var paste protocol.SurfacePaste
	if err := json.Unmarshal(action.message.Payload, &paste); err != nil {
		t.Fatal(err)
	}
	if action.message.Type != protocol.SurfaceControlTypePaste || paste.EntryId != 2 {
		t.Fatalf("wrong action: %+v", action.message)
	}
	frame.ClickAt(ui.Point{X: x, Y: y})
	frame.Key(0, ui.KeyEnter)
	if len(p.out) != 0 {
		t.Fatal("replayed the pending paste")
	}
}

func TestKeyboardScrollDoesNotSelectUnderStationaryPointer(t *testing.T) {
	p := &Panel{mode: "light", locale: "en", opacity: 1}
	p.model.Visible, p.model.Display, p.model.Session = true, "scroll", "scroll"
	for i := range 30 {
		label := fmt.Sprintf("Item %02d", i)
		p.model.Entries = append(p.model.Entries, protocol.EntrySummary{Id: int64(i + 1), Kind: "text", Preview: &label, PrivacyVisibility: "ordinary"})
	}
	frame := ui.NewTester(p.windowContent(), 560, 440)
	r, ok := frame.Find("Item 01")
	if !ok {
		t.Fatal("missing row")
	}
	frame.MoveTo(ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2})
	for range 20 {
		frame.Key(0, ui.KeyDown)
	}
	frame.Frame()
	if p.model.Selected != 21 {
		t.Fatalf("scrolling rows under pointer stole keyboard selection: %d", p.model.Selected)
	}
}

func TestTypingRevokesOldResultsAndKeepsTheSearchField(t *testing.T) {
	p := &Panel{mode: "light", locale: "en", opacity: 1}
	p.model.Visible, p.model.Display, p.model.Session = true, "search", "search"
	label := "Old clipboard entry"
	p.model.Entries = []protocol.EntrySummary{{Id: 1, Kind: "text", Preview: &label, PrivacyVisibility: "ordinary"}}
	frame := ui.NewTester(p.windowContent(), 560, 440)
	if _, found := frame.Find(label); !found {
		t.Fatal("missing initial result")
	}
	frame.Type("alpha")
	frame.Frame()
	if _, found := frame.Find(label); found {
		t.Fatal("changing the query left the previous result visible")
	}
	frame.Type(" beta")
	if p.model.RawQuery != "alpha beta" || p.model.CanSelect() {
		t.Fatalf("search input lost its state during the result update: query %q", p.model.RawQuery)
	}
}

func TestPickerTypeFiltersToggleWithoutLosingSearch(t *testing.T) {
	p := &Panel{mode: "light", locale: "en", opacity: 1}
	p.model.Show("session", "list", protocol.RuntimeState{})
	frame := ui.NewTester(p.windowContent(), 440, 440)
	defer frame.Close()
	frame.Type("notes")
	for _, want := range []string{"image", "file", ""} {
		label := "File"
		if want == "image" {
			label = "Image"
		}
		if err := frame.Click(label); err != nil {
			t.Fatal(err)
		}
		frame.Frame()
		if p.model.Kind != want || p.model.RawQuery != "notes" {
			t.Fatalf("filter=%q want=%q, query=%q", p.model.Kind, want, p.model.RawQuery)
		}
	}
	frame.Type(" today")
	if p.model.RawQuery != "notes today" {
		t.Fatal("filter took keyboard focus")
	}
}

func TestRingThumbnailRequiresSameOrdinaryImage(t *testing.T) {
	row := quickpaste.ViewRow{ID: 7, Kind: "image", Timestamp: 123}
	entry := protocol.DesktopEntry{Id: 7, ContentType: "image", Timestamp: 123, Tags: []string{}}
	if !usableThumbnail(row, entry) {
		t.Fatal("ordinary thumbnail rejected")
	}
	for _, tags := range [][]string{nil, {"password"}, {"sensitive"}, {"密码"}} {
		entry.Tags = tags
		if usableThumbnail(row, entry) {
			t.Fatal("unverified or protected thumbnail accepted")
		}
	}
	entry.Tags = []string{}
	entry.Timestamp++
	if usableThumbnail(row, entry) {
		t.Fatal("stale thumbnail accepted")
	}
}

func TestSingleRingPreviewFollowsSelectionAndRevocation(t *testing.T) {
	p := &Panel{mode: "light", locale: "en", opacity: 1, ringLayout: true, singleRing: true, ringSlots: 8}
	p.model.Show("session", "ring", protocol.RuntimeState{})
	p.model.Loading = false
	p.model.Entries = []protocol.EntrySummary{
		{Id: 1, Kind: "image", SourceApp: "App one", PrivacyVisibility: "ordinary", Timestamp: 100},
		{Id: 2, Kind: "image", SourceApp: "App two", PrivacyVisibility: "ordinary", Timestamp: 120000},
		{Id: 3, Kind: "image", SourceApp: "Private source", PrivacyVisibility: "protected", Timestamp: 300},
	}
	frame := ui.NewTester(p.windowContent(), 440, 440)
	defer frame.Close()
	frame.Frame()
	for i, ts := range []int64{100, 120000} {
		if i != 0 {
			rank, found := frame.Find("2")
			if !found {
				t.Fatal("second entry has no rank")
			}
			frame.MoveTo(ui.Point{X: rank.X + rank.W/2, Y: rank.Y + rank.H/2})
			frame.Frame()
		}
		if _, ok := frame.Find(time.UnixMilli(ts).Format("01/02 15:04")); !ok {
			t.Fatal("missing preview timestamp")
		}
		if _, ok := frame.Find("Private source"); ok {
			t.Fatal("revealed protected metadata")
		}
	}
	p.ring.move(1)
	frame.Frame()
	if _, ok := frame.Find(time.UnixMilli(300).Format("01/02 15:04")); ok {
		t.Fatal("protected timestamp is visible")
	}
	p.model.Clear()
	p.syncRows()
	frame.Frame()
	if _, ok := frame.Find("App one"); ok {
		t.Fatal("revoked ring content is visible")
	}
}

func TestDoubleRingSelectsOnlyEntriesInTheChosenCategory(t *testing.T) {
	for _, dock := range []string{"", "left", "right", "top"} {
		t.Run("dock="+dock, func(t *testing.T) {
			p := &Panel{mode: "light", locale: "en", opacity: 1, ringLayout: true, ringDock: dock, ringSlots: 5, out: make(chan outgoing, 1)}
			p.model.Visible, p.model.Display, p.model.Session = true, "ring", "ring"
			text, link := "Text clip", "Example URL"
			p.model.Entries = []protocol.EntrySummary{
				{Id: 1, Kind: "text", Preview: &text, PrivacyVisibility: "ordinary"},
				{Id: 2, Kind: "link", Preview: &link, PrivacyVisibility: "ordinary"},
				{Id: 3, Kind: "link", Preview: &link, PrivacyVisibility: "protected"},
			}
			t.Cleanup(func() {
				if p.actionDeadline != nil {
					p.actionDeadline.Stop()
				}
				for len(p.out) > 0 {
					(<-p.out).done <- nil
				}
			})
			width, height := 440, 440
			if dock == "top" {
				height = 224
			} else if dock != "" {
				width = 224
			}
			frame := ui.NewTester(p.windowContent(), float32(width), float32(height))
			frame.Frame()
			if alpha := frame.Image().RGBAAt(0, 0).A; alpha != 0 {
				t.Fatalf("the ring paints an opaque window corner: %d", alpha)
			}
			if _, found := frame.Find(p.word("search")); found {
				t.Fatal("the ring contains a search field")
			}
			if _, found := frame.Find("All"); found {
				t.Fatal("the ring contains an All category")
			}
			linkSector, found := frame.Find("Link")
			if !found {
				t.Fatal("missing Link category")
			}
			x, y := linkSector.X+linkSector.W/2, linkSector.Y+linkSector.H/2
			frame.MoveTo(ui.Point{X: x, Y: y})
			frame.Frame()
			if p.ring.kind.Peek() != "url" {
				t.Fatal("pointer movement did not highlight the link category")
			}
			p.ring.choose("text")
			frame.Frame()
			if p.ring.kind.Peek() != "text" {
				t.Fatal("the stationary pointer changed the category")
			}
			frame.ClickAt(ui.Point{X: x, Y: y})
			frame.Frame()
			_, linkVisible := frame.Find("Example URL")
			_, textVisible := frame.Find("Text clip")
			if !linkVisible || textVisible || len(p.out) != 0 {
				t.Fatal("wrong filtered entries or category activated paste")
			}
			// The rank itself is decorative. The sector underneath owns the click.
			rank, found := frame.Find("1")
			if !found {
				t.Fatal("missing rank for the first link")
			}
			frame.ClickAt(ui.Point{X: rank.X + rank.W/2, Y: rank.Y + rank.H/2})
			if len(p.out) != 1 {
				t.Fatal("clicking the outer ring must submit one action")
			}
			action := <-p.out
			action.done <- nil
			var result protocol.SurfacePaste
			if err := json.Unmarshal(action.message.Payload, &result); err != nil {
				t.Fatal(err)
			}
			if result.EntryId != 2 {
				t.Fatalf("wrong clip %d", result.EntryId)
			}
			p.hideLocal()
			frame.Frame()
			if _, visible := frame.Find("Example URL"); visible {
				t.Fatal("hidden panel retained an outer row")
			}
		})
	}
}

func TestDoubleRingDocksToTheActiveDisplay(t *testing.T) {
	area := mygo.Rectangle{X: -1200, Y: 40, Width: 1200, Height: 760}
	for _, input := range []struct {
		x, y, wantX, wantY, wantWidth, wantHeight int
		dock                                      string
	}{
		{-1190, 390, -1200, 170, 224, 440, "left"},
		{-600, 390, -820, 170, 440, 440, ""},
		{-12, 390, -224, 170, 224, 440, "right"},
		{-600, 48, -820, 40, 440, 224, "top"},
	} {
		bounds, dock := ringBounds(mygo.Point{X: input.x, Y: input.y}, area)
		if bounds.X != input.wantX || bounds.Width != input.wantWidth || bounds.Y != input.wantY || bounds.Height != input.wantHeight || dock != input.dock {
			t.Fatalf("cursor %d: wrong bounds %v and dock %q", input.x, bounds, dock)
		}
	}
}

func TestRingTabStaysCenteredAtTheDockedEdge(t *testing.T) {
	// Match the input targets of the native Wayland docking fixture,
	// including when the display does not start at the desktop origin.
	area := mygo.Rectangle{X: -1280, Y: 40, Width: 1280, Height: 720}
	for _, tc := range []struct {
		edge string
		x, y int
		want mygo.Rectangle
	}{
		{"top", 640, 12, mygo.Rectangle{X: -672, Y: 40, Width: 64, Height: 18}},
		{"left", 12, 360, mygo.Rectangle{X: -1280, Y: 368, Width: 18, Height: 64}},
		{"right", 1268, 360, mygo.Rectangle{X: -18, Y: 368, Width: 18, Height: 64}},
	} {
		half, edge := ringBounds(mygo.Point{X: area.X + tc.x, Y: area.Y + tc.y}, area)
		if got := tuckedRingBounds(half, edge); edge != tc.edge || got != tc.want {
			t.Fatalf("%s tab = %+v, want %+v", edge, got, tc.want)
		}
	}
}

func TestCoveQuickPasteClipsTheListButLeavesTheRingOpen(t *testing.T) {
	name := "cove"
	for _, mode := range []string{"light", "dark"} {
		p := &Panel{ringSlots: 6}
		p.model.Visible, p.model.Display, p.model.Session = true, "list", "list"
		p.applyDisplayTheme("en", protocol.SurfaceTheme{Name: &name, Mode: mode, Opacity: .65})
		if frame := p.windowFrame(); frame.Kind != windowappearance.Blur || frame.Radius != 16 {
			t.Fatalf("%s picker material %q, radius %g", mode, frame.Kind, frame.Radius)
		}
		view := ui.NewTester(p.windowContent(), 440, 440)
		list := view.Image()
		for _, x := range []int{2, 437} {
			for _, y := range []int{2, 437} {
				if list.RGBAAt(x, y).A != 0 {
					t.Fatalf("%s picker leaked a corner at %d,%d", mode, x, y)
				}
			}
		}
		if list.RGBAAt(24, 24).A < 150 {
			t.Fatal("missing list surface")
		}
		p.ringLayout = true
		p.syncRows()
		p.syncScene()
		view.Frame()
		if p.windowFrame().Kind != "" || view.Image().RGBAAt(24, 24).A != 0 {
			t.Fatal("ring inherited the rectangular list backdrop")
		}
	}
}

func TestPassivePanelFocusFollowsExplicitQueryClick(t *testing.T) {
	for _, builtin := range model.BuiltinThemes() {
		id := builtin.ID
		for _, mode := range []string{"light", "dark"} {
			t.Run(id+"/"+mode, func(t *testing.T) {
				p := &Panel{passivePointer: true}
				p.model.Visible, p.model.Display, p.model.Session = true, "passive", "passive"
				title := "Draft document"
				p.model.Entries = []protocol.EntrySummary{{Id: 1, Kind: "text", Preview: &title, PrivacyVisibility: "ordinary"}}
				display := protocol.SurfaceTheme{Name: &id, Mode: mode, Opacity: .65}
				wire, err := json.Marshal(display)
				if err != nil || protocol.Validate("SurfaceTheme", wire) != nil {
					t.Fatalf("surface wire rejected builtin %s", id)
				}
				p.applyDisplayTheme("en", display)
				frame := ui.NewTester(p.windowContent(), 560, 440)
				frame.Frame()
				label := p.word("search")
				row, ok := frame.Find(title)
				if !ok {
					t.Fatal("result missing")
				}
				frame.MoveTo(ui.Point{X: row.X + row.W/2, Y: row.Y + row.H/2})
				frame.Frame()
				if frame.Focused(label) {
					t.Fatal("opening the panel or hovering a row focused search")
				}
				if err := frame.Click(label); err != nil {
					t.Fatal(err)
				}
				frame.Frame()
				if !frame.Focused(label) {
					t.Fatal("explicit search click did not focus the field")
				}
				frame.Compose("文", 1)
				if !p.model.Composing || p.model.CanSelect() {
					t.Fatal("composition must suspend result selection")
				}
				frame.Compose("", 0)
			})
		}
	}
}

func TestDarwinTicketLabelsManualCopyWithoutRequestingForegroundOffer(t *testing.T) {
	manual := true
	panel := &Panel{local: &desktopPresenter{ticket: protocol.QuickTicket{ManualCopy: &manual}}, mode: "light", locale: "en", opacity: 1}
	panel.model.Show("session", "display", protocol.RuntimeState{})
	frame := ui.NewTester(panel.windowContent(), 560, 440)
	_, notice := frame.Find(panel.word("manual_paste"))
	_, hint := frame.Find(panel.word("copy_hint"))
	_, pasteHint := frame.Find(panel.word("hint"))
	if !notice || !hint || pasteHint || panel.local.ticket.ForegroundCopy != nil {
		t.Fatal("manual ticket must present the copy-only picker without a client clipboard offer")
	}
}
