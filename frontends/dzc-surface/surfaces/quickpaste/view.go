package quickpaste

import (
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/quickpaste"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/internal/desktop/platform"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/internal/windowappearance"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/controls"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/patterns"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/theme"
)

// panelScene changes when a different display or appearance is mounted. The
// retained controls read a separate signal for results, selection and status.
type panelScene struct {
	display     string
	ring        bool
	unavailable string
	appearance  *theme.Appearance
}

type pickerStatus struct {
	loading, disabled, notice bool
	err                       string
}

const pickerResultHeight = 48

type pickerViewState struct {
	scene     *ui.Signal[panelScene]
	query     *ui.Signal[string]
	rows      *ui.Signal[*quickpaste.View]
	selected  *ui.Signal[any]
	status    *ui.Signal[pickerStatus]
	scroll    *ui.ScrollState
	list      *ui.ListElement[patterns.PickerResult, any]
	indexByID map[int64]int
}

func (p *Panel) ensureView() {
	if p.visual != nil {
		return
	}
	p.visual = &pickerViewState{
		scene: ui.NewSignal(panelScene{}), query: ui.NewSignal(""),
		rows: ui.NewSignal[*quickpaste.View](nil), selected: ui.NewSignal[any](nil),
		status: ui.NewSignal(pickerStatus{}),
	}
	p.ringGeometry = ui.NewSignal(ringGeometry{})
}

func (p *Panel) syncScene() {
	p.ensureView()
	scene := panelScene{display: p.model.Display, ring: p.ringLayout, appearance: p.appearance}
	if p.local != nil {
		scene.unavailable = p.local.unavailable
	}
	p.visual.scene.Set(scene)
}

func (p *Panel) syncStatus() {
	p.ensureView()
	p.visual.status.Set(pickerStatus{
		loading: p.model.Loading, disabled: p.model.Loading || p.model.Composing || p.model.PendingAction != "",
		notice: p.model.ShowNotice, err: p.model.Error,
	})
}

func (p *Panel) syncRows() {
	p.syncStatus()
	if p.ringLayout {
		menu := p.ensureRing()
		if p.ringExpanded != nil {
			menu.clear()
		} else {
			menu.refresh(p.ringSlots)
		}
		return
	}
	if !p.model.Visible {
		p.visual.indexByID = nil
		p.visual.rows.Set(nil)
		p.visual.selected.Set(nil)
		return
	}
	rows := p.model.CaptureView(p.word("hidden"))
	indices := make(map[int64]int, rows.Len(&p.model))
	for index := range rows.Len(&p.model) {
		row, _ := rows.Row(&p.model, index)
		indices[row.ID] = index
	}
	p.visual.indexByID = indices
	p.visual.rows.Set(rows)
	p.syncSelection(rows)
}

func (p *Panel) syncSelection(rows *quickpaste.View) {
	if row, ok := rows.Row(&p.model, p.model.Selected); ok {
		p.visual.selected.Set(row.ID)
	} else {
		p.visual.selected.Set(nil)
	}
}

func (p *Panel) ensureRing() *ringMenu {
	if p.ring == nil {
		p.ring = newRingMenu(&p.model, func() string { return p.word("hidden") }, p.paste)
		p.ring.single = p.singleRing
		// Resolve the connection after NewWindow returns, at interaction time.
		menu := p.ring
		menu.onKind = func(kind string) bool {
			if p.window == nil || p.local == nil && p.init == nil {
				return false
			}
			if p.ring == menu && (p.model.Filter(kind) || p.model.Error != "") {
				p.query(0)
			}
			return true
		}
	}
	return p.ring
}

func (p *Panel) windowContent() func() {
	p.ensureView()
	p.syncRows()
	p.syncRingGeometry()
	p.syncScene()
	return p.drawWindow
}

func (p *Panel) drawWindow() {
	transparent := ui.LightTheme()
	transparent.Background = style.Transparent
	ui.Current().SetTheme(transparent)
	ui.Dynamic(func() {
		scene := p.visual.scene.Get()
		if scene.display != "" || scene.unavailable != "" {
			p.drawScene(scene)
		}
	})
}

// ManualCopy reports whether a selection can only copy to the clipboard.
func (p *Panel) ManualCopy() bool {
	return platform.NativeWayland() || p.local != nil && p.local.ticket.ManualCopy != nil && *p.local.ticket.ManualCopy
}

// FirstResultBounds reports the first fully visible item at the top of the
// linear picker. Loading the model can precede the first frame with rows.
func (p *Panel) FirstResultBounds() ui.Rect {
	v := p.visual
	if v == nil || v.list == nil || p.ringLayout || !p.model.CanSelect() || v.status.Peek().disabled {
		return ui.Rect{}
	}
	if row, ok := v.rows.Peek().Row(&p.model, 0); !ok || row.ID != p.model.Entries[0].Id {
		return ui.Rect{}
	}
	first, end := v.list.Visible()
	if first != 0 || end == 0 || v.list.ContentHeight() < pickerResultHeight || v.scroll.Y() != 0 {
		return ui.Rect{}
	}
	bounds := v.list.Bounds()
	if bounds.W <= 0 || bounds.H < pickerResultHeight {
		return ui.Rect{}
	}
	bounds.H = pickerResultHeight
	return bounds
}

func (p *Panel) drawScene(scene panelScene) {
	if !scene.ring && p.window != nil && p.lastInput != (ringInput{}) {
		p.lastInput = ringInput{}
		p.window.SetInputRegion(nil)
		platform.SetFallbackShape(p.window, func() []mygo.Rectangle { return nil })
	}
	tokens := theme.Select(p.mode)
	picker := p.picker
	if scene.appearance != nil {
		tokens = scene.appearance.Tokens
	} else {
		picker = patterns.NewPickerSurface(theme.PickerAppearance{Radius: float32(tokens.Radius)}, tokens, "", nil)
	}
	t := ui.LightTheme()
	if p.mode == "dark" {
		t = ui.DarkTheme()
	}
	theme.Apply(t, tokens)
	// Legacy themes may leave white text on a pale accent.
	t.AccentText = t.WithAccent(t.Accent).AccentText
	frame := p.frame
	if scene.ring || p.outline != nil && p.outline.Kind == "path" {
		frame = frame.Contour()
	}
	frame.Observe(ui.Current(), p.window, p.mode, "quick-paste", p.opacityPercent, nil)
	background := t.Background.Alpha(float32(p.opacity))
	pref := ui.Current().Preferences()
	solid := pref.HighContrast || pref.ReduceTransparency
	if solid {
		background = t.Background.Alpha(1)
	}
	t.Inverse, t.InverseText = t.Text, background
	t.Inverse.A, t.InverseText.A = 255, 255
	t.Background = style.Transparent
	panel := func(padding, gap float32) ui.Element {
		if p.window != nil && !scene.ring && windowappearance.SystemGlass(p.windowFrame().Kind) {
			// Keep the AppKit backing view in sync with history and preview,
			// including while an accessibility preference covers it with a
			// solid surface. Disabling that preference can reuse this window.
			windowappearance.TintGlass(p.window, background, int(p.opacity*100))
			if !solid {
				return ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Padding(padding), style.Gap(gap))
			}
		}
		element := picker.Panel(ui.Current(), background, padding, gap)
		if scene.ring || solid {
			return element
		}
		if frame.Kind == windowappearance.LiquidGlass {
			// PickerTint has an 82% floor for ordinary floating lists.
			// Glass already has its own adjustable compositor layer.
			element.Style(style.Background(background))
		}
		return p.windowFrame().Panel(element, p.window, p.mode, func() int {
			return int(82 + 18*p.opacity)
		})
	}
	ui.Themed(t).Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
		switch {
		case scene.unavailable != "":
			panel(float32(tokens.Padding), 12).
				Style(style.Align(style.Center), style.Justify(style.Center)).Children(func() {
				ui.Text(p.word(scene.unavailable))
				picker.Action(ui.Current(), p.word("close")).OnClick(func() { p.dismiss("cancel") })
			})
			ui.Shortcut(0, ui.KeyEscape, func() { p.dismiss("cancel") })
		case scene.ring:
			p.drawRing(patterns.PickerTint(background), scene.display)
		default:
			surface := panel(12, 8)
			radius := t.Radius
			if frame.CanvasCorners() && !solid {
				radius = frame.Radius
			} else if p.squarePicker {
				radius = 0
			}
			windowappearance.BindOutline(p.window, surface, p.outline, radius)
			windowappearance.PadContent(surface, p.outline, 12)
			p.drawLinear(picker, tokens, surface, scene.display)
		}
	})
}

func (p *Panel) drawLinear(picker patterns.PickerSurface, tokens theme.Tokens, panel ui.Element, display string) {
	panel.Children(func() {
		var list *ui.ListElement[patterns.PickerResult, any]
		appearance := picker.Style(ui.Current())
		input := picker.Query(ui.Current(), p.visual.query, p.word("search"))
		if p.passivePointer {
			input.OnPointer(func(event ui.PointerEvent) { platform.FocusEditablePointer(p.window, event) })
		} else {
			input.AutoFocus()
		}
		type queryState struct {
			text      string
			composing bool
		}
		ui.Watch(func() queryState { return queryState{p.visual.query.Get(), input.Composing()} }, func(value, _ queryState) {
			if p.model.Visible && p.model.Display == display {
				p.edit(value.text, value.composing)
			}
		})
		input.OnTextKey(func(key ui.TextKey) bool { return p.linearKey(key, display, list) })
		p.drawFilters(display)
		ui.Shortcut(0, ui.KeyEscape, func() {
			if p.model.Visible && p.model.Display == display {
				p.dismiss("cancel")
			}
		})
		copyOnly := p.ManualCopy()
		ui.Dynamic(func() {
			status := p.visual.status.Get()
			notice := ""
			if copyOnly {
				notice = "manual_paste"
				if status.notice {
					notice = "copy_notice"
				}
			} else if status.notice {
				notice = "paste_notice"
			}
			if notice != "" {
				ui.Text(p.word(notice)).Style(style.Padding(6), style.BorderWidth(1), style.BorderColor(style.Palette.Border), style.Radius(float32(tokens.Radius)))
			}
		})
		list = patterns.PickerResults(patterns.PickerResultsOptions{
			Style: appearance, Items: p.pickerResults, Selected: p.visual.selected,
			RowHeight:   pickerResultHeight,
			Disabled:    func() bool { return p.visual.status.Get().disabled },
			OnHighlight: func(item patterns.PickerResult) { p.pickResult(item, false) },
			OnActivate: func(item patterns.PickerResult) {
				if !input.Composing() {
					p.pickResult(item, true)
				}
			},
		})
		scroll := ui.NewScrollState()
		p.visual.scroll, p.visual.list = scroll, list
		list.TrackScroll(scroll)
		size := list.Size()
		type scrollPosition struct {
			offset, end float32
			rows        *quickpaste.View
			size        ui.Size
		}
		ui.Watch(func() scrollPosition {
			return scrollPosition{scroll.Y(), scroll.MaxY(), p.visual.rows.Get(), size.Get()}
		}, func(position, _ scrollPosition) {
			if p.window != nil && p.model.Display == display && position.end-position.offset < 3*pickerResultHeight {
				_, last := list.Visible()
				p.model.NearEnd(last, p.window.Update, p.query)
			}
		})
		ui.OnCleanup(func() {
			if p.visual.list == list {
				p.visual.scroll, p.visual.list = nil, nil
			}
		})
		ui.Dynamic(func() {
			status := p.visual.status.Get()
			rows := p.visual.rows.Get()
			count := rows.Len(&p.model)
			if count == 0 && status.err == "" {
				label := "empty"
				if status.loading {
					label = "loading"
				}
				ui.Text(p.word(label)).Style(style.Padding(12), style.TextColor(style.Palette.TextMuted))
			}
			if status.err != "" {
				ui.Text(status.err).Style(style.TextColor(style.Palette.Danger))
				picker.Action(ui.Current(), p.word("retry")).OnClick(func() { p.query(0) })
			}
			if status.loading && count > 0 {
				ui.Text(p.word("loading")).Style(style.FontSize(float32(tokens.FontSize-2)), style.TextColor(style.Palette.TextMuted))
			}
		})
		hint := "hint"
		if copyOnly {
			hint = "copy_hint"
		}
		ui.Text(p.word(hint)).Style(style.FontSize(float32(tokens.FontSize-2)), style.TextColor(style.Palette.TextMuted))
	})
}

func (p *Panel) drawFilters(display string) {
	active := ui.NewSignal(p.model.Kind)
	options := make([]controls.FilterOption, 0, len(ringCategories))
	for _, kind := range ringCategories {
		options = append(options, controls.FilterOption{ID: kind, Label: p.word("kind_" + kind)})
	}
	controls.FilterGroup(active, options, controls.FilterGroupAppearance{
		Group: func(row ui.Element) {
			size := row.Size()
			row.Style(style.Gap(4), style.Height(30), style.Shrink(0), style.Dynamic(func() style.Attr {
				if size.Get().Width >= 396 {
					return style.Overflow(style.Clip)
				}
				return style.Overflow(style.ScrollX)
			}))
		},
		Choice: func(button ui.Element, option controls.FilterOption, selected func() bool) {
			t := ui.Current().Theme()
			button.KeepFocus().Style(style.Height(28), style.Grow(1), style.Shrink(0), style.PaddingX(4),
				style.Align(style.Center), style.Justify(style.Center), style.Radius(min(t.Radius, 14)),
				style.Dynamic(func() style.Attr {
					base, over := t.Text.Alpha(.055), t.Accent.Alpha(.16)
					if selected() {
						base, over = t.Accent, t.Accent.Mix(t.AccentText, .09)
					}
					return style.Of(style.Background(base), style.Hover(style.Background(over)))
				})).Children(func() {
				ui.Text(option.Label).Style(style.SingleLine(true), style.FontSize(12), style.TextColor(func() style.Color {
					if selected() {
						return style.Palette.AccentText
					}
					return style.Palette.Text
				})).PassThrough(true)
			})
		},
	})
	ui.Watch(active.Get, func(kind, _ string) {
		if p.model.Display == display && p.model.Filter(kind) {
			p.resetList()
			p.syncStatus()
			p.query(0)
		}
	})
}

func (p *Panel) linearKey(key ui.TextKey, display string, list *ui.ListElement[patterns.PickerResult, any]) bool {
	if key.Key == ui.KeyEnter {
		p.diagnosticRecord(map[string]any{"stage": "enter_gate", "visible": p.model.Visible,
			"same_display": p.model.Display == display, "modifiers_clear": key.Mods == 0, "native_text_current": key.Text() == p.visual.query.Peek()})
	}
	if !p.model.Visible || p.model.Display != display {
		return true
	}
	if key.Mods != 0 {
		return false
	}
	rows := p.visual.rows.Peek()
	switch key.Key {
	case ui.KeyEscape:
		p.dismiss("cancel")
	case ui.KeyDown, ui.KeyUp:
		if _, selectable := rows.SelectedID(&p.model); selectable {
			delta := 1
			if key.Key == ui.KeyUp {
				delta = -1
			}
			p.model.Move(delta)
			p.syncSelection(rows)
			list.ScrollTo(p.model.Selected, style.Center)
		}
	case ui.KeyEnter:
		if key.Text() == p.visual.query.Peek() {
			p.paste(rows)
		}
	default:
		return false
	}
	return true
}

func (p *Panel) pickerResults() []patterns.PickerResult {
	rows := p.visual.rows.Get()
	items := make([]patterns.PickerResult, 0, rows.Len(&p.model))
	for index := range rows.Len(&p.model) {
		row, _ := rows.Row(&p.model, index)
		label := row.Text
		switch label {
		case "[image]":
			label = p.word("image")
		case "[rich_text]":
			label = p.word("rich_text")
		case "[url]", "[link]":
			label = p.word("link")
		case "[file]", "[files]", "[video]", "[code]":
			if label == "["+row.Kind+"]" {
				label = p.word("kind_" + ringCategory(row.Kind))
			}
		}
		items = append(items, patterns.PickerResult{Key: row.ID, PickerItem: patterns.PickerItem{Label: label, Detail: row.SourceApp}})
	}
	return items
}

func (p *Panel) pickResult(item patterns.PickerResult, activate bool) {
	if !p.model.CanSelect() {
		return
	}
	id, _ := item.Key.(int64)
	index, found := p.visual.indexByID[id]
	if !found {
		return
	}
	rows := p.visual.rows.Peek()
	if row, current := rows.Row(&p.model, index); !current || row.ID != id {
		return
	}
	p.model.Selected = index
	p.syncSelection(rows)
	if activate {
		p.paste(rows)
	}
}
