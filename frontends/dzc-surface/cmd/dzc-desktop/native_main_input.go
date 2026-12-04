package main

import (
	"runtime"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/entryedit"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/history"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/texttransform"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/theme"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/uikit"
)

func (n *nativeMain) selectedEntry() (protocol.DesktopEntry, bool) {
	i := n.history.SelectedIndex()
	if n.session == nil || n.history.Failed() || i < 0 || i >= n.history.Count() {
		return protocol.DesktopEntry{}, false
	}
	return n.history.Row(i), true
}

func (n *nativeMain) navigateHistory(delta int) {
	if n.session == nil || n.history.Failed() || n.history.Count() == 0 {
		return
	}
	if n.hover.owns(n.preview) {
		n.closePreview()
	}
	n.hover.reset()
	if n.keyboard {
		n.history.MoveSelection(delta)
	} else {
		n.history.SelectIndex(0)
		n.keyboard = true
	}
	n.list.List.ScrollTo(n.history.SelectedIndex(), ui.Center)
}

func (n *nativeMain) searchKey(key ui.TextKey) bool {
	if key.Mods != 0 || n.showSettings || n.hasHistoryDialog() {
		return false
	}
	if n.tagLibrary == nil && n.tagSuggestionKey(key) {
		return true
	}
	switch key.Key {
	case ui.KeyEscape:
		if !n.closePreview() {
			n.focusList = true
			if n.tagLibrary == nil && n.query == "" && n.preferences["app.show_search_box"] == "false" {
				n.temporarySearch = false
			}
		}
		return true
	case ui.KeyUp, ui.KeyDown:
		if n.preferences[protocol.SettingArrowKeySelection] != "true" {
			return false
		}
		if key.Text() == n.historyQuery() {
			if key.Key == ui.KeyUp {
				n.navigateHistory(-1)
			} else {
				n.navigateHistory(1)
			}
		}
		return true
	case ui.KeyEnter:
		if key.Text() == n.historyQuery() && n.keyboard {
			n.activateSelectedHistory()
		}
		return true
	}
	return false
}

func (n *nativeMain) activateSelectedHistory() {
	if batch := n.activeTagBatch(); batch != nil {
		if row, ok := n.selectedEntry(); ok {
			n.toggleTagBatchRow(batch, row.Id, n.history.Generation())
		}
		return
	}
	n.selectedAction(history.Paste)
}

func (n *nativeMain) selectedAction(action history.RowAction) {
	if row, ok := n.selectedEntry(); ok {
		n.rowAction(row, n.history.Generation(), action)
	}
}

func (n *nativeMain) historyWheel(event ui.InputEvent) bool {
	if event.Kind != ui.InputScroll || event.Mods != 0 || event.Momentum ||
		n.tagLibrary != nil || n.hasHistoryDialog() || n.preferences["app.show_search_box"] != "false" {
		return false
	}
	if event.DY < -5 && n.historyScroll.Y > 0 {
		n.towardsTop = event.Time
		n.searchWheel = 0
		return false
	}
	if event.DY < -5 && !n.temporarySearch && event.Time.Sub(n.towardsTop) > 250*time.Millisecond {
		n.searchWheel -= event.DY
		if n.searchWheel > 45 {
			n.temporarySearch = true
			return true
		}
	} else {
		n.searchWheel = 0
	}
	if event.DY > 10 && n.temporarySearch && strings.TrimSpace(n.query) == "" {
		n.temporarySearch = false
		n.focusList = true
		return true
	}
	return false
}

func (n *nativeMain) closePreview() bool {
	if n.preview == nil || n.preview.flyout.EntryID() == 0 {
		return false
	}
	n.preview.clear()
	return true
}

func (n *nativeMain) showPreview(row protocol.DesktopEntry, generation uint64, bounds ui.Rect) {
	if n.preview == nil || n.window == nil || n.session == nil || n.history.Generation() != generation || n.history.Failed() || n.showSettings {
		return
	}
	if n.preview.flyout.EntryID() == row.Id {
		return
	}
	reveal := nativeConcealed(row)
	if reveal && !n.canUseProtectedRow(row) {
		return
	}
	var placement *previewPlacement
	if bounds.W > 0 && bounds.H > 0 {
		source := mygo.Rectangle{X: int(bounds.X), Y: int(bounds.Y), Width: int(bounds.W), Height: int(bounds.H)}
		placement = &previewPlacement{
			Point: mygo.Point{X: source.X + source.Width + 12, Y: source.Y}, Source: source,
		}
	}
	a := n.previewAppearance()
	n.preview.present(n.window, n.preview.flyout.Sequence()+1, row.Id, n.history.State(), reveal, placement, a)
}

func (n *nativeMain) previewKeyboardRow(row protocol.DesktopEntry, generation uint64, bounds ui.Rect) {
	if n.previewSelection == row.Id || n.preferences["app.preview_keyboard_enabled"] != "true" {
		return
	}

	// A closed preview stays closed until keyboard navigation selects another row.
	n.previewSelection = row.Id
	n.showPreview(row, generation, bounds)
}

func (n *nativeMain) previewAppearance() previewAppearance {
	opacity := opacityPreference(n.preferences["app.preview_opacity"], n.preferences["app.surface_opacity"])
	language := string(n.language())
	preset := n.preset()
	appearance := theme.Appearance{Mode: n.mode, Locale: language, Opacity: float64(opacity) / 100, Tokens: preset.Tokens()}
	appearance.Tokens.FontSize = nativeItemSize.value(n.preferences)
	if tint := preset.SurfaceTint(); tint != "" {
		appearance.Tokens.Background = tint
	}
	if font := nativeInterfaceFont(n.preferences); font != "" {
		appearance.Tokens.FontFamilies = []string{font}
	}
	return previewAppearance{
		Language: language, BaseTheme: n.themeBase(), Palette: &appearance, Opacity: opacity, Dark: n.mode == "dark",
		Title:        n.text("preview_toolbar_title"),
		Pin:          n.text("preview_toolbar_pin"),
		Close:        n.text("preview_toolbar_close"),
		Drag:         n.text("preview_toolbar_drag"),
		Retry:        n.text("common_retry"),
		Concealed:    n.text("native_preview_hidden"),
		Failed:       n.text("native_preview_failed"),
		OpacityLabel: n.text("preview_toolbar_opacity"),
		ZoomIn:       n.text("preview_toolbar_zoom_in"),
		ZoomOut:      n.text("preview_toolbar_zoom_out"),
		Fit:          n.text("preview_toolbar_fit"),
		FitLabel:     n.text("preview_toolbar_fit_label"),
		Actual:       n.text("preview_toolbar_actual", "Actual size"),
		ImageZoom:    n.text("preview_toolbar_zoom"),
	}
}

func (n *nativeMain) historyShortcuts(c *ui.Context, queryFocused bool) {
	if n.showEmoji && !n.showSettings {
		c.OnShortcut(0, ui.KeyEscape, n.closeEmoji)
		return
	}
	if n.showSettings || n.hasHistoryDialog() {
		return
	}
	c.OnShortcut(ui.Ctrl, ui.KeyF, func() { n.focusSearch = true })
	if n.tagLibrary == nil {
		c.OnShortcut(ui.Ctrl, ui.KeyN, func() { n.addHistoryEntry("") })
	}
	if queryFocused {
		return
	}
	batch := n.activeTagBatch() != nil
	if batch || n.preferences[protocol.SettingArrowKeySelection] == "true" {
		navigate := func(delta int) {
			n.navigateHistory(delta)
			if batch {
				n.focusList = true
			}
		}
		c.OnShortcut(0, ui.KeyUp, func() { navigate(-1) })
		c.OnShortcut(0, ui.KeyDown, func() { navigate(1) })
		c.OnShortcut(0, ui.KeyEnter, func() {
			if n.keyboard {
				n.activateSelectedHistory()
			}
		})
	}
	if !batch {
		c.OnShortcut(ui.Ctrl, ui.KeyC, func() { n.selectedAction(history.Copy) })
		if n.tagLibrary != nil && n.keyboard {
			c.OnShortcut(0, ui.KeyDelete, func() {
				if row, ok := n.selectedEntry(); ok {
					n.requestRowDeletion(row, n.history.Generation())
				}
			})
		}
	}
	c.OnShortcut(0, ui.KeyEscape, func() {
		if n.closePreview() {
			return
		}
		if n.keyboard && n.history.SelectedIndex() > 0 {
			n.history.SelectIndex(0)
			n.list.List.ScrollTo(0, ui.Start)
		} else if n.window != nil {
			n.shell.hideMain(n.window)
		}
	})
}

type nativeEntryMenu struct {
	id         int64
	generation uint64
	drawn      bool
}

func (n *nativeMain) menuActive() bool {
	return n.entryContext != nil || n.menu.Active()
}

func (n *nativeMain) closeMenus() bool {
	active := n.menuActive()
	n.menu.Close()
	n.entryContext = nil
	return active
}

func (n *nativeMain) entryMenu(c *ui.Context, kit uikit.Kit, card ui.Element, row protocol.DesktopEntry, generation uint64) {
	menu := n.entryContext
	if menu != nil && (menu.id != row.Id || menu.generation != generation) {
		menu = nil
	}
	open := menu != nil
	kit.AttachContextMenu(c, card, &open, func() []uikit.MenuAction {
		if menu == nil {
			n.menu.Close()
			menu = &nativeEntryMenu{id: row.Id, generation: generation}
			n.entryContext = menu
			n.hover.reset()
			n.closePreview()
			if texttransform.TextEntry(row.ContentType) && (!nativeConcealed(row) || n.canUseProtectedRow(row)) {
				n.loadMenuTransforms()
			}
		}
		menu.drawn = true
		return n.entryMenuActions(row, generation, card.Bounds())
	})
	if !open && menu != nil && menu == n.entryContext {
		n.entryContext = nil
	}
}

func (n *nativeMain) entryMenuActions(row protocol.DesktopEntry, generation uint64, bounds ui.Rect) []uikit.MenuAction {
	disabled := n.mutating || n.history.Failed() || n.history.Generation() != generation
	concealed, protected := nativeConcealed(row), n.protectedBody(row)
	contentVisible := !concealed || protected != nil
	contentDisabled := disabled || !contentVisible
	action := func(label string, unavailable bool, kind history.RowAction) uikit.MenuAction {
		return uikit.MenuAction{Label: label, Disabled: unavailable, Run: func() { n.rowAction(row, generation, kind) }}
	}
	actions := []uikit.MenuAction{action(n.text("common_copy"), contentDisabled, history.Copy)}
	if entryedit.SupportsKind(row.ContentType) {
		actions = append(actions, uikit.MenuAction{Label: n.text("edit_item"), Disabled: contentDisabled,
			Run: func() { n.editHistoryEntry(row, generation) }})
	}
	actions = append(actions, uikit.MenuAction{Label: n.text("native_edit_tags"), Disabled: disabled,
		Run: func() { n.editTags(row, generation) }})
	if row.ContentType == "rich_text" {
		actions = append(actions, action(n.text("native_paste_formatted"), contentDisabled, history.PasteFormatted))
	}
	textTools := texttransform.TextEntry(row.ContentType)
	if textTools {
		actions = append(actions, uikit.MenuAction{Label: n.text("native_qr_code"), Disabled: contentDisabled,
			Run: func() { n.openQR(row, generation) }})
	}
	if row.ContentType == "image" {
		if row.Id > 0 && contentVisible {
			status := n.ocrStatus(row, protected)
			label := n.text("native_ocr_recognize")
			if status == "processing" {
				label = n.text("ocr_processing")
			}
			actions = append(actions, uikit.MenuAction{Label: label, Disabled: !n.eligibleOCR(row, generation) || n.private ||
				n.ocr.Recognizing() || status == "processing", Run: func() { n.recognizeOCR(row, generation) }})
			if status == "done" {
				actions = append(actions, uikit.MenuAction{Label: n.text("native_ocr_copy"), Disabled: !n.eligibleOCR(row, generation),
					Run: func() { n.copyOCR(row, generation) }})
			}
		}
		actions = append(actions, action(n.text("native_copy_base64"), contentDisabled, history.CopyImageAsBase64))
	}
	actions = append(actions,
		uikit.MenuAction{Label: n.text("preview_toolbar_title"), Disabled: contentDisabled, Run: func() { n.showPreview(row, generation, bounds) }},
		action(n.text("common_paste"), contentDisabled, history.Paste))
	if row.Id > 0 {
		actions = append(actions, action(n.text("open"), contentDisabled, history.Open))
	}
	pinLabel := n.text("pin")
	if row.IsPinned {
		pinLabel = n.text("unpin")
	}
	actions = append(actions,
		uikit.MenuAction{Label: n.text("delete", "Delete entry"), Disabled: disabled,
			Run: func() { n.requestRowDeletion(row, generation) }},
		action(pinLabel, disabled, history.TogglePin),
		action(n.shareLabel(), contentDisabled || row.Id == 0, history.Share))
	if textTools && contentVisible {
		toolsDisabled := contentDisabled || concealed && !n.canUseProtectedRow(row)
		choices := make([]uikit.MenuAction, 0, len(n.transformKinds))
		for _, kind := range n.transformKinds {
			label := kind.LabelZh
			if n.language() == "en" {
				label = kind.LabelEn
			}
			choices = append(choices, uikit.MenuAction{Label: label, Disabled: toolsDisabled,
				Run: func() { n.copyMenuTransform(row, generation, kind.Id) }})
		}
		if len(choices) == 0 {
			label := n.text("native_transform_unavailable")
			if n.menuTransformsLoading {
				label = n.text("common_loading")
			}
			choices = append(choices, uikit.MenuAction{Label: label, Disabled: true})
		}
		actions = append(actions, uikit.MenuAction{Label: n.text("native_transformations"), Disabled: toolsDisabled, Children: choices})
	}
	if row.Id != 0 {
		var privacy []uikit.MenuAction
		for _, action := range n.privacyFeedbackActions() {
			privacy = append(privacy, uikit.MenuAction{Label: action.label, Run: func() { n.openPrivacyFeedback(row, generation, action) }})
		}
		privacy = append(privacy, uikit.MenuAction{Label: n.text("privacy_rules_manage"), Run: n.showPrivacyRuleManager})
		actions = append(actions, uikit.MenuAction{Label: n.text("privacy_management"), Disabled: !n.canOpenHistoryDialog() || disabled,
			Children: privacy})
	}
	return actions
}

func (n *nativeMain) shareLabel() string {
	if runtime.GOOS == "linux" {
		return n.text("native_share_email")
	}
	return n.text("native_share")
}
