package main

import (
	"runtime"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/entryedit"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/history"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/texttransform"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/internal/windowappearance"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/controls"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/theme"
	nativerecipes "github.com/qiyuanhuakai/deziro-ui/packages/ui-presets/recipes/native"
)

func (n *nativeMain) selectedEntry() (protocol.DesktopEntry, bool) {
	i := n.history.SelectedIndex()
	if n.session == nil || n.history.Failed() || i < 0 || i >= n.history.Count() {
		return protocol.DesktopEntry{}, false
	}
	return n.history.Row(i), true
}

func (n *nativeMain) historyArrowDelta(key ui.Key) int {
	if grid, ok := n.list.List.(*historyMasonry); ok {
		index := n.history.SelectedIndex()
		return grid.neighbor(index, key) - index
	}
	if key == ui.KeyUp || key == ui.KeyLeft {
		return -1
	}
	return 1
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
	if n.list.List != nil {
		n.list.List.ScrollTo(n.history.SelectedIndex(), style.Center)
	}
}

func (n *nativeMain) searchKey(key ui.TextKey) bool {
	if key.Mods != 0 || n.showSettings || n.hasHistoryDialog() {
		return false
	}
	defer n.syncNativeView()
	if n.tagLibrary == nil && n.tagSuggestionKey(key) {
		return true
	}
	switch key.Key {
	case ui.KeyEscape:
		if !n.closePreview() {
			n.focusList = true
			if n.tagLibrary == nil && n.query == "" && n.preferences["app.show_search_box"] == "false" {
				n.temporarySearch = false
				n.syncClipboardSearch()
			}
		}
		return true
	case ui.KeyUp, ui.KeyDown:
		if n.preferences[protocol.SettingArrowKeySelection] != "true" {
			return false
		}
		if key.Text() == n.historyQuery() {
			n.navigateHistory(n.historyArrowDelta(key.Key))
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

// An inactive history pane leaves the current editor focused. An explicit action that
// requires keyboard input or foreground-protected content can activate it.
func (n *nativeMain) focusForInteraction() {
	if n.shell != nil && n.shell.passivePointer && n.window != nil && n.window.IsVisible() && !n.window.IsFocused() {
		if runtime.GOOS == "darwin" && !mygo.App.IsActive() {
			n.capturePassiveTarget()
		}
		n.window.Focus()
	}
}

func (n *nativeMain) selectedAction(action history.RowAction) {
	if row, ok := n.selectedEntry(); ok {
		n.rowAction(row, n.history.Generation(), action)
	}
}

func (n *nativeMain) historyWheel(event ui.ScrollEvent) bool {
	if event.Mods != 0 || event.Momentum ||
		n.tagLibrary != nil || n.hasHistoryDialog() || n.preferences["app.show_search_box"] != "false" {
		return false
	}
	now := time.Now()
	if event.DY < -5 && n.historyScrollY() > 0 {
		n.towardsTop = now
		n.searchWheel = 0
		return false
	}
	if event.DY < -5 && !n.temporarySearch && now.Sub(n.towardsTop) > 250*time.Millisecond {
		n.searchWheel -= event.DY
		if n.searchWheel > 45 {
			n.temporarySearch = true
			n.syncClipboardSearch()
			return true
		}
	} else {
		n.searchWheel = 0
	}
	if event.DY > 10 && n.temporarySearch && strings.TrimSpace(n.query) == "" {
		n.temporarySearch = false
		n.syncClipboardSearch()
		n.focusList = true
		n.syncNativeView()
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
	opacity := opacityPreference(n.preferences["app.preview_opacity"])
	frame := n.windowFrame()
	language := string(n.language())
	preset := n.preset()
	appearance := theme.Appearance{Mode: n.mode, Locale: language, Opacity: float64(opacity) / 100, Tokens: preset.Tokens()}
	appearance.Tokens.FontSize = nativeItemSize.value(n.preferences)
	if tint := preset.SurfaceTint(); tint != "" {
		appearance.Tokens.Background = tint
	}
	if active := n.importedTheme; active != nil && active.skin != nil {
		if w, err := active.skin.Window(n.mode, active.skin.UsesWindowTint(n.mode) || windowappearance.Available(frame.Kind)); err == nil {
			appearance.Tokens.Background = windowFillHex(w)
			if frame.CanvasCorners() {
				appearance.Tokens.Radius = int(w.Radius)
			}
		}
	}
	if font := nativeInterfaceFont(n.preferences); font != "" {
		appearance.Tokens.FontFamilies = []string{font}
	}
	result := previewAppearance{
		Frame: frame, Palette: &appearance, Opacity: opacity, Dark: n.mode == "dark",
		toolbarKit: n.portableThemeKit(), custom: n.importedTheme.usesCustomTint(n.mode), viewer: n.importedTheme.viewerPaint(n.mode),
	}
	result.localize(n.language())
	return result
}

func (a *previewAppearance) localize(lang nativeLanguage) {
	a.Language = string(lang)
	a.Title = lang.text("preview_toolbar_title")
	a.Pin = lang.text("preview_toolbar_pin")
	a.Close = lang.text("preview_toolbar_close")
	a.Drag = lang.text("preview_toolbar_drag")
	a.Retry = lang.text("common_retry")
	a.Concealed = lang.text("native_preview_hidden")
	a.Failed = lang.text("native_preview_failed")
	a.OpacityLabel = lang.text("preview_toolbar_opacity")
	a.ZoomIn = lang.text("preview_toolbar_zoom_in")
	a.ZoomOut = lang.text("preview_toolbar_zoom_out")
	a.Fit = lang.text("preview_toolbar_fit")
	a.FitLabel = lang.text("preview_toolbar_fit_label")
	a.Actual = lang.text("preview_toolbar_actual", "Actual size")
	a.ImageZoom = lang.text("preview_toolbar_zoom")
}

func (n *nativeMain) historyShortcuts(tagQueryFocused *bool) {
	if n.showEmoji && !n.showSettings {
		ui.Shortcut(0, ui.KeyEscape, n.viewAction(n.closeEmoji))
		return
	}
	if n.showSettings || n.hasHistoryDialog() {
		return
	}
	available := func() bool { return !n.showSettings && !n.showEmoji && !n.hasHistoryDialog() && !n.menuActive() }
	outsideQuery := func() bool {
		return available() && !n.tagSuggestions.focused && !n.tagSuggestions.visible &&
			(n.tagLibrary == nil || !*tagQueryFocused)
	}
	ui.Shortcut(ui.Cmd, ui.KeyF, func() {
		if available() {
			n.requestSearchFocus()
		}
	})
	if n.tagLibrary == nil {
		ui.Shortcut(ui.Cmd, ui.KeyN, func() {
			if available() && n.tagLibrary == nil {
				n.addHistoryEntry("")
			}
		})
	}
	if n.activeTagBatch() != nil || n.activeLayout() != nil && n.preferences[protocol.SettingArrowKeySelection] != "false" || n.preferences[protocol.SettingArrowKeySelection] == "true" {
		navigate := func(key ui.Key) {
			if outsideQuery() {
				n.navigateHistory(n.historyArrowDelta(key))
				if n.activeTagBatch() != nil {
					n.focusList = true
				}
				n.syncNativeView()
			}
		}
		ui.Shortcut(0, ui.KeyUp, func() { navigate(ui.KeyUp) })
		ui.Shortcut(0, ui.KeyDown, func() { navigate(ui.KeyDown) })
		if n.activeLayout() != nil {
			ui.Shortcut(0, ui.KeyLeft, func() {
				if n.gridColumns > 1 {
					navigate(ui.KeyLeft)
				}
			})
			ui.Shortcut(0, ui.KeyRight, func() {
				if n.gridColumns > 1 {
					navigate(ui.KeyRight)
				}
			})
		}
		ui.Shortcut(0, ui.KeyEnter, func() {
			if outsideQuery() && n.keyboard {
				n.activateSelectedHistory()
			}
		})
	}
	if n.activeTagBatch() == nil {
		ui.Shortcut(ui.Cmd, ui.KeyC, func() {
			if outsideQuery() && n.activeTagBatch() == nil {
				n.selectedAction(history.Copy)
			}
		})
		if n.tagLibrary != nil {
			ui.Shortcut(0, ui.KeyDelete, func() {
				if outsideQuery() && n.tagLibrary != nil && n.keyboard {
					if row, ok := n.selectedEntry(); ok {
						n.requestRowDeletion(row, n.history.Generation())
					}
				}
			})
		}
	}
	ui.Shortcut(0, ui.KeyEscape, func() {
		if !outsideQuery() || n.closePreview() {
			return
		}
		if n.keyboard && n.history.SelectedIndex() > 0 {
			n.history.SelectIndex(0)
			n.syncNativeView()
			if n.list.List != nil {
				n.list.List.ScrollTo(0, style.Start)
			}
		} else if n.window != nil {
			n.shell.hideMain(n.window)
		}
	})
}

type nativeEntryMenu struct {
	open *ui.Signal[bool]
}

func (n *nativeMain) menuActive() bool {
	return n.entryContext != nil || n.menu.Active()
}

func (n *nativeMain) closeMenus() bool {
	active := n.menuActive()
	if menu := n.entryContext; menu != nil {
		n.entryContext = nil
		menu.open.Set(false)
	}
	n.menu.Close()
	return active
}

func (n *nativeMain) glassContextMenu() bool {
	return n.windowFrame().Kind == windowappearance.LiquidGlass &&
		(n.importedTheme == nil || n.importedTheme.skin != nil)
}

// A popup covers text, not just the window's backdrop. Give it its own
// opacity instead of passing the reduced card tint to both popup levels.
func (n *nativeMain) glassMenuAppearance(opaque bool) theme.ContextMenuAppearance {
	look := nativerecipes.ContextMenu(n.themeBase(), n.mode)
	if active := n.importedTheme; active != nil && active.skin != nil {
		if appearance, err := active.skin.Appearance(n.mode); err == nil {
			look = appearance.ContextMenu()
		}
	}
	opacity := nativeContextMenuOpacity.value(n.preferences)
	if opaque {
		opacity = 100
	}
	for _, panel := range []*theme.WidgetStyle{&look.Root.Panel, &look.Submenu.Panel} {
		panel.Fill[3] = uint8((255*opacity + 50) / 100)
		panel.FillRange = nil
		panel.LiquidGlass = opacity > 0 && opacity < 100
		// The full glass lens uses a fixed 38% tint. Menus always use the
		// host-glass rim and the exact selected alpha, even over an opaque
		// custom background. Never re-sample text below the popup.
		panel.TransparentCanvas = func() bool { return true }
		panel.BackdropBlur, panel.BackdropBlurOpacity = 0, nil
	}
	return look
}

func (n *nativeMain) entryMenu(c *ui.Context, card ui.Element, row protocol.DesktopEntry, generation uint64) {
	menu := &nativeEntryMenu{open: ui.NewSignal(false)}
	clear := func() {
		if n.entryContext == menu {
			n.entryContext = nil
		}
	}
	ui.Watch(menu.open.Get, func(open, _ bool) {
		if !open {
			clear()
		}
	})
	ui.OnCleanup(clear)
	actions := func() []controls.ContextAction {
		if n.entryContext != menu {
			n.focusForInteraction()
			n.closeMenus()
			n.entryContext = menu
			n.hover.reset()
			n.closePreview()
			if texttransform.TextEntry(row.ContentType) && (!nativeConcealed(row) || n.canUseProtectedRow(row)) {
				n.loadMenuTransforms()
			}
		}
		return n.entryMenuActions(row, generation, card.Bounds())
	}
	if scoped := n.portableOnlyKit(); scoped != nil {
		scoped.AttachContextMenu(c, card, menu.open, actions)
		return
	}
	if n.glassContextMenu() {
		controls.AttachStyledContextMenu(c, card, menu.open, controls.ContextMenuOptions{
			InterfaceFont: nativeInterfaceFont(n.preferences),
			Appearance: func() theme.ContextMenuAppearance {
				prefs := c.Preferences()
				return n.glassMenuAppearance(prefs.ReduceTransparency || prefs.HighContrast)
			},
		}, actions)
		return
	}
	n.desktopStyles().AttachContextMenu(c, card, menu.open, actions)
}

func (n *nativeMain) entryMenuActions(row protocol.DesktopEntry, generation uint64, bounds ui.Rect) []controls.ContextAction {
	disabled := n.mutating || n.history.Failed() || n.history.Generation() != generation
	concealed, protected := nativeConcealed(row), n.protectedBody(row)
	contentVisible := !concealed || protected != nil
	contentDisabled := disabled || !contentVisible
	action := func(label string, unavailable bool, kind history.RowAction) controls.ContextAction {
		return controls.ContextAction{Label: label, Disabled: unavailable, Run: func() { n.rowAction(row, generation, kind) }}
	}
	actions := []controls.ContextAction{action(n.text("common_copy"), contentDisabled, history.Copy)}
	if entryedit.SupportsKind(row.ContentType) {
		actions = append(actions, controls.ContextAction{Label: n.text("edit_item"), Disabled: contentDisabled,
			Run: n.viewAction(func() { n.editHistoryEntry(row, generation) })})
	}
	actions = append(actions, controls.ContextAction{Label: n.text("native_edit_tags"), Disabled: disabled,
		Run: func() { n.editTags(row, generation) }})
	if row.ContentType == "rich_text" {
		actions = append(actions, action(n.text("native_paste_formatted"), contentDisabled, history.PasteFormatted))
	}
	textTools := texttransform.TextEntry(row.ContentType)
	if textTools {
		actions = append(actions, controls.ContextAction{Label: n.text("native_qr_code"), Disabled: contentDisabled,
			Run: n.viewAction(func() { n.openQR(row, generation) })})
	}
	if row.ContentType == "image" {
		if nativeOCRSource(row.Id) && contentVisible {
			status := n.ocrStatus(row, protected)
			label := n.text("native_ocr_recognize")
			if status == "processing" {
				label = n.text("ocr_processing")
			}
			actions = append(actions, controls.ContextAction{Label: label, Disabled: !n.eligibleOCR(row, generation) || n.private ||
				n.ocr.Recognizing() || status == "processing", Run: n.viewAction(func() { n.recognizeOCR(row, generation) })})
			if status == "done" {
				actions = append(actions, controls.ContextAction{Label: n.text("native_ocr_copy"), Disabled: !n.eligibleOCR(row, generation),
					Run: n.viewAction(func() { n.copyOCR(row, generation) })})
			}
		}
		actions = append(actions, action(n.text("native_copy_base64"), contentDisabled, history.CopyImageAsBase64))
	}
	actions = append(actions,
		controls.ContextAction{Label: n.text("preview_toolbar_title"), Disabled: contentDisabled, Run: func() { n.showPreview(row, generation, bounds) }},
		action(n.text("common_paste"), contentDisabled, history.Paste))
	if row.Id > 0 || runtime.GOOS == "darwin" && row.Id < 0 {
		actions = append(actions, action(n.text("open"), contentDisabled, history.Open))
	}
	pinLabel := n.text("pin")
	if row.IsPinned {
		pinLabel = n.text("unpin")
	}
	actions = append(actions,
		controls.ContextAction{Label: n.text("delete", "Delete entry"), Disabled: disabled,
			Run: func() { n.requestRowDeletion(row, generation) }},
		action(pinLabel, disabled, history.TogglePin),
		action(n.shareLabel(), contentDisabled || row.Id == 0, history.Share))
	if textTools && contentVisible {
		toolsDisabled := contentDisabled || concealed && !n.canUseProtectedRow(row)
		if n.menuTransformsVersion == nil {
			n.menuTransformsVersion = ui.NewSignal(uint64(0))
		}
		actions = append(actions, controls.ContextAction{
			Label: n.text("native_transformations"), Disabled: toolsDisabled,
			ChildrenFor: func() []controls.ContextAction {
				n.menuTransformsVersion.Get()
				choices := make([]controls.ContextAction, 0, len(n.transformKinds))
				for _, kind := range n.transformKinds {
					label := kind.LabelZh
					if n.language() == "en" {
						label = kind.LabelEn
					}
					choices = append(choices, controls.ContextAction{Label: label, Disabled: toolsDisabled,
						Run: n.viewAction(func() { n.copyMenuTransform(row, generation, kind.Id) })})
				}
				if len(choices) == 0 {
					label := n.text("native_transform_unavailable")
					if n.menuTransformsLoading {
						label = n.text("common_loading")
					}
					choices = append(choices, controls.ContextAction{Label: label, Disabled: true})
				}
				return choices
			},
		})
	}
	if row.Id != 0 {
		var privacy []controls.ContextAction
		for _, action := range n.privacyFeedbackActions() {
			privacy = append(privacy, controls.ContextAction{Label: action.label,
				Run: n.viewAction(func() { n.openPrivacyFeedback(row, generation, action) })})
		}
		privacy = append(privacy, controls.ContextAction{Label: n.text("privacy_rules_manage"), Run: n.viewAction(n.showPrivacyRuleManager)})
		actions = append(actions, controls.ContextAction{Label: n.text("privacy_management"), Disabled: !n.canOpenHistoryDialog() || disabled,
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
