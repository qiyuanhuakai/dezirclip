package main

import (
	"encoding/json"
	"image/color"
	"testing"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-presets"
)

func TestNativePortableCardActionsKeepTheirFocusAndDispatch(t *testing.T) {
	raw, err := presets.ReadRecipe("macos")
	if err != nil {
		t.Fatal(err)
	}
	var document map[string]any
	if err := json.Unmarshal(raw, &document); err != nil {
		t.Fatal(err)
	}
	mode := document["modes"].(map[string]any)["light"].(map[string]any)
	primary := mode["recipes"].(map[string]any)["primaryButton"].(map[string]any)
	primary["default"].(map[string]any)["fill"] = "warning"
	primary["hover"] = map[string]any{"fill": "success"}
	primary["pressed"] = map[string]any{"fill": "danger"}
	colorRole := func(name string) color.RGBA {
		c := style.Hex(mode["tokens"].(map[string]any)[name].(string))
		return color.RGBA{R: c.R, G: c.G, B: c.B, A: c.A}
	}
	content, err := json.Marshal(document)
	if err != nil {
		t.Fatal(err)
	}
	recipe := json.RawMessage(content)
	catalog, err := json.Marshal([]protocol.DesktopThemePackage{{
		Format: "dezirclip-theme", Version: 2, Id: "card-actions", Name: "Card actions", Base: "macos", Recipe: &recipe,
	}})
	if err != nil {
		t.Fatal(err)
	}
	for _, compact := range []bool{false, true} {
		name := "normal"
		if compact {
			name = "compact"
		}
		t.Run(name, func(t *testing.T) {
			n := nativeMain{session: t.Context(), mode: "light", preferences: map[string]string{"app.language": "en"},
				cardTagColors: map[string]string{},
			}
			if compact {
				n.preferences["app.compact_mode"] = "true"
			}
			n.configureThemes("custom:card-actions", "", string(catalog))
			n.theme = "custom:card-actions"
			setHistoryInstance(&n.history, "toolbar-fixture")
			const summary = "Clipboard item with a tag"
			setHistoryRows(&n.history, []protocol.DesktopEntry{{
				Id: 9, ContentType: "text", Preview: summary, Tags: []string{"Work"},
			}}, 1)
			n.history.SelectIndex(0)
			view := ui.NewTester(n.windowContent(), 480, 320)
			label := n.text("native_edit_tags")
			assertAction := func(role string) ui.AccessInfo {
				t.Helper()
				action, ok := view.AccessByRole(ui.RoleButton, label)
				if !ok || action.Disabled || action.Offscreen || !action.Selected {
					t.Fatalf("unreachable selected tag action: %+v", action)
				}
				frame, want := view.Image(), colorRole(role)
				matching := 0
				for y := int(action.Bounds.Y) + 2; y < int(action.Bounds.Y+action.Bounds.H)-2; y++ {
					for x := int(action.Bounds.X) + 2; x < int(action.Bounds.X+action.Bounds.W)-2; x++ {
						if frame.RGBAAt(x, y) == want {
							matching++
						}
					}
				}
				if matching < 5 {
					t.Fatalf("tag action has %d pixels of %s paint %v", matching, role, want)
				}
				return action
			}

			if err := view.Focus(summary); err != nil {
				t.Fatal(err)
			}
			view.Advance(400 * time.Millisecond)
			action := assertAction("warning")
			view.MoveTo(action.Bounds.Center())
			view.Advance(400 * time.Millisecond)
			assertAction("success")
			view.PressButton(action.Bounds.Center(), 0, 1)
			view.Advance(400 * time.Millisecond)
			assertAction("danger")
			view.ReleaseButton(action.Bounds.Center(), 0)
			if n.tags == nil || n.mutating {
				t.Fatal("clicking the tag action did not open the editor for the current row")
			}
			view.Key(0, ui.KeyEscape)
			if n.tags != nil {
				t.Fatal("Escape did not dismiss the tag editor")
			}

			view.MoveTo(ui.Point{X: 1, Y: 1})
			if err := view.Focus(summary); err != nil {
				t.Fatal(err)
			}
			if err := view.Focus(label); err != nil {
				t.Fatal(err)
			}
			view.Advance(400 * time.Millisecond)
			if action := assertAction("warning"); !action.Focused {
				t.Fatalf("keyboard focus did not reach the compact action: %+v", action)
			}
			view.Key(0, ui.KeyEnter)
			if n.tags == nil || n.mutating {
				t.Fatal("keyboard activation did not open the row's tag editor")
			}
		})
	}
}

func TestNativeBuiltinCardActionEnterDoesNotPaste(t *testing.T) {
	for _, mode := range []string{"normal", "compact"} {
		t.Run(mode, func(t *testing.T) {
			const rowLabel = "Clipboard fixture"
			n := nativeMain{session: t.Context(), mode: "light", theme: "macos",
				preferences: map[string]string{"app.language": "en"}, cardTagColors: map[string]string{},
			}
			if mode == "compact" {
				n.preferences["app.compact_mode"] = "true"
			}
			setHistoryInstance(&n.history, "toolbar-fixture")
			setHistoryRows(&n.history, []protocol.DesktopEntry{{Id: 9, ContentType: "text", Preview: rowLabel, Tags: []string{"Work"}}}, 1)
			n.history.SelectIndex(0)

			view := ui.NewTester(n.windowContent(), 480, 320)
			if err := view.Focus(rowLabel); err != nil {
				t.Fatal(err)
			}
			label := n.text("native_edit_tags")
			if err := view.Focus(label); err != nil {
				t.Fatal(err)
			}
			view.Advance(400 * time.Millisecond)
			if action, found := view.AccessByRole(ui.RoleButton, label); !found || !action.Focused || action.Disabled || action.Offscreen {
				t.Fatalf("the toolbar did not keep its focused action visible: %+v", action)
			}
			view.Key(0, ui.KeyEnter)
			if n.tags == nil || n.mutating {
				t.Fatal("Enter should open the focused tag editor without dispatching the row's Paste action")
			}
		})
	}
}
