package main

import (
	"context"
	"errors"
	"fmt"
	"image"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/history"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/skinlayout"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/taglibrary"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/surfaces/quickpaste"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/desktop"
)

type sampleFrame struct {
	File       string                 `json:"file"`
	ID         string                 `json:"id"`
	Language   string                 `json:"language"`
	Scene      string                 `json:"scene"`
	Mode       string                 `json:"mode"`
	Width      int                    `json:"width"`
	Height     int                    `json:"height"`
	Scale      float64                `json:"scale"`
	Time       int                    `json:"timeMs"`
	Synthetic  bool                   `json:"synthetic"`
	Background bool                   `json:"simulatedBackground"`
	Layout     string                 `json:"layout"`
	Columns    int                    `json:"columns"`
	Material   desktop.MaterialReport `json:"material"`
	Elements   []sampleElement        `json:"elements"`
}

type sampleElement struct {
	Name   string   `json:"name"`
	Role   string   `json:"role"`
	State  []string `json:"state"`
	Bounds ui.Rect  `json:"bounds"`
}

func (s *sampleTheme) window(o sampleOptions, frame *sampleFrame) (*nativeMain, error) {
	id := "custom:" + s.entry.Id
	n := &nativeMain{theme: id, mode: o.mode, pinned: true, importedTheme: s.active, importedThemes: []protocol.DesktopThemePackage{*s.entry}}
	n.preferences = map[string]string{"app.language": o.language, "app.theme": id, "app.color_mode": o.mode,
		"app.emoji_panel_enabled": "true", "app.window_pinned": "true", "app.deduplicate": "true",
		"app.show_search_box": "true", "app.surface_opacity": "65", "app.preview_opacity": "88", skinlayout.Setting: id}
	if o.compact {
		n.preferences["app.compact_mode"] = "true"
	}
	if o.noBlur {
		n.preferences["app.surface_opacity"] = "100"
		n.preferences["app.preview_opacity"] = "100"
	}
	state := protocol.RuntimeState{ServiceInstanceId: "isolated-preview", PrivacyEpoch: 1}
	language := n.language()
	rows := previewHistoryRows(language)
	switch o.scene {
	case "search":
		n.query = language.text("author_query")
		rows = rows[:1]
	case "settings":
		n.showSettings, n.settingsSection = true, "clipboard"
		n.settingsOpen = map[string]*ui.Signal[bool]{"clipboard": ui.NewSignal(true)}
	case "tags":
		n.tagLibrary = &nativeTagLibrary{Navigation: taglibrary.Navigation{Selected: language.text("author_work"), Sort: "time"}}
		_, request := n.tagCatalog.Begin(context.Background(), state)
		n.tagCatalog.Complete(request, state, taglibrary.NewSnapshot(map[string]uint64{language.text("author_work"): 2, language.text("author_todo"): 1, language.text("author_life"): 1}), nil)
		rows = rows[:2]
		rows[1].Tags = []string{language.text("author_work")}
	}
	n.history.Reset(state, n.historyFilter())
	if !n.history.Apply(n.history.Request(), history.Page{State: state, Rows: rows, Total: uint64(len(rows))}) {
		return nil, errors.New("cannot prepare preview entries")
	}
	n.history.SelectIndex(min(len(rows)-1, 1))
	if o.scene == "dialog" && !n.history.RequestClear() {
		return nil, errors.New("cannot preview confirmation")
	}
	frame.Layout = "standard"
	if l := n.activeLayout(); l != nil {
		if branch := l.At(float32(o.width)); branch != nil {
			frame.Layout = "narrow"
			if branch == &l.Wide {
				frame.Layout = "wide"
			}
		} else {
			frame.Layout = "standard (not enough space)"
		}
	}
	if skin := s.active.skin; skin != nil {
		historyWindow := o.scene != "quick" && o.scene != "ring" && o.scene != "single-ring" && o.scene != "preview"
		frame.Background = historyWindow && !o.noBlur && n.windowFrame().Kind != "contour" && skin.Material() != "opaque"
		if frame.Background {
			n.preferences[backgroundSetting] = "synthetic.png"
			n.preferences["app.custom_background_opacity"] = "100"
			n.background = nativeBackground{key: n.backgroundKey(state), bitmap: previewWallpaper()}
		}
		surface := s.active.frame(o.mode)
		if historyWindow {
			surface = n.windowFrame()
		} else if o.scene == "ring" || o.scene == "single-ring" {
			surface = surface.Contour()
		}
		frame.Material = surface.Report(nil, o.mode, ui.Preferences{ReduceTransparency: o.noBlur}, n.authorizedBackground() != nil)
	} else {
		frame.Material = desktop.MaterialReport{Requested: s.active.base, Effective: "tint", Status: "approximate", Reason: "legacy-palette"}
	}
	return n, nil
}

func (s *sampleTheme) view(n *nativeMain, o sampleOptions) func() {
	switch o.scene {
	case "quick", "ring", "single-ring":
		a := compiledSurfaceAppearance(n.preferences, n.mode, s.active.base, s.entry, s.active)
		panel := new(quickpaste.Panel)
		panel.SetAppearance(a.quickPaste, a.preset.Picker(), "", a.pickerKit, a.frame)
		slots, dock := 8, o.dock
		if dock == "none" {
			dock = ""
		} else {
			slots = 5
		}
		var outline *skinlayout.Shape
		if l := n.activeLayout(); l != nil && l.QuickPaste != nil {
			q := l.QuickPaste
			if dock == "" && q.FullSectors > 0 {
				slots = q.FullSectors
			}
			if dock != "" && q.HalfSectors > 0 {
				slots = q.HalfSectors
			}
			outline = q.Window
		}
		return panel.SampleView(o.language, o.scene, dock, slots, outline)
	case "preview":
		a := n.previewAppearance()
		p := &pinnedPreview{ticket: pinPreviewRequest{Appearance: a}, body: &previewBody{source: "DezirClip · " + n.text("author_sample"), kind: "image", bitmap: previewWallpaper()}}
		p.opacity.applyPreference(a.Opacity)
		return func() { ui.Current().SetTheme(a.theme()); p.view() }
	}
	return n.windowContent()
}

func (s *sampleTheme) render(o sampleOptions) (sampleFrame, *image.RGBA, error) {
	frame := sampleFrame{ID: s.entry.Id, Language: o.language, Scene: o.scene, Mode: o.mode, Time: o.timeMS, Width: o.width, Height: o.height, Scale: o.scale,
		Synthetic: true, File: o.mode + "-" + o.scene + ".png"}
	n, err := s.window(o, &frame)
	if err != nil {
		return frame, nil, err
	}
	v := ui.NewTester(s.view(n, o), float32(o.width), float32(o.height))
	v.SetPreferences(ui.Preferences{ReduceMotion: o.reduceMotion, ReduceTransparency: o.noBlur})
	v.SetScale(float32(o.scale))
	v.Frame()
	if o.scene == "menu" || o.scene == "history" {
		if n.list.List == nil {
			return frame, nil, errors.New("preview list is not visible")
		}
		if o.scene == "history" {
			n.list.List.Focus()
		}
		rect := n.list.List.Bounds()
		at := ui.Point{X: rect.X + min(38, rect.W/6), Y: rect.Y + min(34, rect.H/3)}
		// Anchor to a laid-out row, including short compact rows and
		// mixed-DPI displays. The gap between rows must stay non-interactive.
		for _, node := range v.AccessAll() {
			if node.Role == ui.RoleListItem && !node.Offscreen && node.Bounds.W > 0 && node.Bounds.H > 0 {
				at = ui.Point{X: node.Bounds.X + min(38, node.Bounds.W/4), Y: node.Bounds.Center().Y}
				break
			}
		}
		v.MoveTo(at)
		if o.scene == "menu" {
			v.RightClickAt(at)
			v.Frame()
			if !n.menuActive() {
				return frame, nil, errors.New("preview context menu did not open")
			}
		}
	}
	if s.elapsed > 0 {
		v.Advance(time.Duration(s.elapsed) * time.Millisecond)
	} else {
		v.Advance(320 * time.Millisecond)
	}
	frame.Columns = n.gridColumns
	for _, item := range v.AccessAll() {
		if item.Offscreen || item.Bounds.Empty() {
			continue
		}
		e := sampleElement{Name: item.Name, Bounds: item.Bounds}
		switch item.Role {
		case ui.RoleButton:
			e.Role = "button"
		case ui.RoleSwitch, ui.RoleCheckBox:
			e.Role = "toggle"
		case ui.RoleSlider:
			e.Role = "slider"
		case ui.RoleTextField:
			e.Role = "field"
			if item.Search {
				e.Role = "search"
			}
		case ui.RoleListItem:
			e.Role = "card"
		case ui.RoleDialog, ui.RoleAlertDialog:
			e.Role = "dialog"
		case ui.RoleMenuItem, ui.RoleMenuItemCheckBox, ui.RoleMenuItemRadio:
			e.Role = "menuItem"
		case ui.RoleComboBox, ui.RolePopUpButton, ui.RoleMenuButton:
			e.Role = "picker"
		case ui.RoleStatus:
			e.Role = "status"
		case ui.RoleText:
			e.Role = "text"
		default:
			continue
		}
		if e.Name == "" {
			e.Name = item.Placeholder
		}
		if item.Disabled {
			e.State = append(e.State, "disabled")
		}
		if item.Selected || item.Checked {
			e.State = append(e.State, "selected")
		}
		if item.Focused {
			e.State = append(e.State, "focus")
		}
		if item.Expanded {
			e.State = append(e.State, "open")
		}
		if len(e.State) == 0 {
			e.State = []string{"default"}
		}
		frame.Elements = append(frame.Elements, e)
	}
	img := v.Image()
	if img == nil || img.Bounds().Empty() {
		return frame, nil, fmt.Errorf("empty %s image", o.scene)
	}
	return frame, img, nil
}
