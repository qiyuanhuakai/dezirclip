package quickpaste

import (
	"encoding/json"
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/theme"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/uikit"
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
		panel.applyAppearance(theme.Appearance{Mode: mode, Locale: "en", Opacity: .85, Tokens: tokens}, uikit.NewKit(mode, tokens, nil))
		panel.model.Visible, panel.model.Display, panel.model.Session = true, "visual", "visual"
		panel.model.Selected = 0
		for i, value := range []string{"[image]", "https://github.com/qiyuanhuakai/dezirclip", "A rich text note with formatting and a long readable preview", "Design notes for the native clipboard panel", "A short note"} {
			value := value
			panel.model.Entries = append(panel.model.Entries, protocol.EntrySummary{Id: int64(i + 1), Kind: "text", Preview: &value, SourceApp: "DezirClip", PrivacyVisibility: "ordinary"})
		}
		frame := ui.NewTester(panel.view, 480, 360).Image()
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
	tester := ui.NewTester(panel.view, 560, 440)
	for _, name := range []string{"retro", "mica", "acrylic", "macos", "liquid-glass", "scifi"} {
		for _, mode := range []string{"light", "dark"} {
			for _, opacity := range []float64{0, .65, 1} {
				panel.applyDisplayTheme("en", protocol.SurfaceTheme{Name: &name, Mode: mode, Opacity: opacity})
				tester.Frame()
				frame := tester.Image()
				got := frame.RGBAAt(550, 220)
				wantAlpha := (0.82 + 0.18*opacity) * 255
				if got.A < 150 || float64(got.A) > wantAlpha+2 {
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

func TestPointerSelectionLeavesStationaryPointerOutOfKeyboardNavigation(t *testing.T) {
	p := &Panel{mode: "light", locale: "en", opacity: 1}
	p.model.Visible, p.model.Display, p.model.Session = true, "pointer", "pointer"
	for i, label := range []string{"First item", "Second item", "Third item"} {
		p.model.Entries = append(p.model.Entries, protocol.EntrySummary{Id: int64(i + 1), Kind: "text", Preview: &label, PrivacyVisibility: "ordinary"})
	}
	frame := ui.NewTester(p.view, 560, 440)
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
	frame := ui.NewTester(p.view, 560, 440)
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
	frame := ui.NewTester(p.view, 560, 440)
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
	frame := ui.NewTester(p.view, 560, 440)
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
			frame := ui.NewTester(p.view, float32(width), float32(height))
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
			if err := frame.Click("Example URL"); err != nil {
				t.Fatal(err)
			}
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
