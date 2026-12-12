package quickpaste

import (
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/quickpaste"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/internal/desktop/platform"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/controls"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/patterns"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/theme"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/uikit"
)

// panelScene changes when a different display or appearance is mounted. The
// retained controls read a separate signal for results, selection and status.
type panelScene struct {
	display           string
	ring, unavailable bool
	appearance        *theme.Appearance
	scopedKit         *controls.Kit
}

type pickerStatus struct {
	loading, disabled, notice bool
	err                       string
}

type pickerViewState struct {
	scene     *ui.Signal[panelScene]
	query     *ui.Signal[string]
	rows      *ui.Signal[*quickpaste.View]
	selected  *ui.Signal[any]
	status    *ui.Signal[pickerStatus]
	scroll    *ui.ScrollState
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
	p.visual.scene.Set(panelScene{
		display: p.model.Display, ring: p.ringLayout,
		unavailable: p.local != nil && p.local.unavailable, appearance: p.appearance,
		scopedKit: p.scopedKit,
	})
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
	}
	return p.ring
}

func pickerTint(background style.Color) style.Color {
	background.A = uint8(0.82*255 + 0.18*float32(background.A) + 0.5)
	return background
}

func (p *Panel) view() {
	p.ensureView()
	transparent := ui.LightTheme()
	transparent.Background = style.Transparent
	ui.Current().SetTheme(transparent)
	p.syncRows()
	p.syncRingGeometry()
	p.syncScene()
	ui.Dynamic(func() {
		scene := p.visual.scene.Get()
		if scene.display != "" || scene.unavailable {
			p.drawScene(scene)
		}
	})
}

func (p *Panel) drawScene(scene panelScene) {
	tokens := theme.Select(p.mode)
	kit := uikit.Kit{Mode: p.mode}
	if scene.appearance != nil {
		tokens, kit = scene.appearance.Tokens, p.kit
	}
	t := ui.LightTheme()
	if p.mode == "dark" {
		t = ui.DarkTheme()
	}
	theme.Apply(t, tokens)
	background := t.Background.Alpha(float32(p.opacity))
	t.Inverse, t.InverseText = t.Text, background
	t.Inverse.A, t.InverseText.A = 255, 255
	t.Background = style.Transparent
	ui.Themed(t).Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
		switch {
		case scene.unavailable:
			kit.FloatingPanel(ui.Current(), pickerTint(background), float32(tokens.Padding), 12).
				Style(style.Align(style.Center), style.Justify(style.Center)).Children(func() {
				ui.Text(p.word("unavailable"))
				p.actionButton(kit, "close", func() { p.dismiss("cancel") })
			})
			ui.Shortcut(0, ui.KeyEscape, func() { p.dismiss("cancel") })
		case scene.ring:
			p.drawRing(pickerTint(background), scene.display)
		default:
			p.drawLinear(kit, scene.scopedKit, tokens, background, scene.display)
		}
	})
}

func (p *Panel) actionButton(kit uikit.Kit, key string, action func()) {
	kit.Button(ui.Current(), uikit.ButtonOptions{Label: p.word(key)}).OnClick(action)
}

func (p *Panel) drawLinear(kit uikit.Kit, scoped *controls.Kit, tokens theme.Tokens, background style.Color, display string) {
	c := ui.Current()
	var panel ui.Element
	if scoped == nil {
		panel = kit.QuickPastePanel(background)
	} else {
		panel = scoped.Scope(c).Style(style.Width(style.Fill), style.Height(style.Fill), style.Padding(12), style.Gap(8),
			style.Dynamic(func() style.Attr {
				palette := scoped.Theme(c)
				fill := pickerTint(background)
				if c.Preferences().HighContrast {
					fill = palette.Background
				}
				return style.Of(style.Background(fill), style.Radius(palette.Radius), style.BorderWidth(1), style.BorderColor(palette.Border))
			}))
	}
	panel.Children(func() {
		var list *ui.ListElement[patterns.PickerResult, any]
		var appearance patterns.PickerStyle
		var input *ui.TextInputElement
		label := p.word("search")
		if scoped == nil {
			appearance = kit.PickerStyle()
			input = patterns.PickerQuery(p.visual.query, label, appearance)
		} else {
			palette := scoped.Theme(c)
			appearance = patterns.PickerStyle{Radius: palette.Radius, Selection: palette.Selection,
				Transition: time.Duration(tokens.TransitionMs) * time.Millisecond}
			input = scoped.SearchField(ui.Current(), p.visual.query, controls.SearchFieldOptions{Label: label, Placeholder: label})
		}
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
		ui.Shortcut(0, ui.KeyEscape, func() {
			if p.model.Visible && p.model.Display == display {
				p.dismiss("cancel")
			}
		})
		copyOnly := platform.NativeWayland()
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
			RowHeight:   48,
			Disabled:    func() bool { return p.visual.status.Get().disabled },
			OnHighlight: func(item patterns.PickerResult) { p.pickResult(item, false) },
			OnActivate: func(item patterns.PickerResult) {
				if !input.Composing() {
					p.pickResult(item, true)
				}
			},
		})
		scroll := ui.NewScrollState()
		p.visual.scroll = scroll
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
			if p.window != nil && p.model.Display == display && position.end-position.offset < 3*48 {
				_, last := list.Visible()
				p.model.NearEnd(last, p.window.Update, p.query)
			}
		})
		ui.OnCleanup(func() { p.visual.scroll = nil })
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
				retry := func() { p.query(0) }
				if scoped == nil {
					p.actionButton(kit, "retry", retry)
				} else {
					scoped.Button(ui.Current(), controls.ButtonOptions{Label: p.word("retry")}).OnClick(retry)
				}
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
