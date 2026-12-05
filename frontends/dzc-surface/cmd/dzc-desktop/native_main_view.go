package main

import (
	"runtime"
	"strconv"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/entryedit"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/history"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/internal/desktop/platform"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/controls"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/patterns"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/uikit"
)

func (n *nativeMain) currentSurfaceOpacity() int {
	if n.surfaceOpacityDraft != nil {
		return *n.surfaceOpacityDraft
	}
	return opacityPreference(n.preferences["app.surface_opacity"])
}

func (n *nativeMain) mainKit() uikit.Kit {
	return n.preset().Kit().WithInterfaceFont(nativeInterfaceFont(n.preferences)).
		WithMonospaceFont(n.preferences[protocol.SettingFontMono]).
		WithSurfaceOpacity(n.currentSurfaceOpacity())
}

const nativeAppearanceMotion = 160 * time.Millisecond

var nativePanelEnter = ui.ElementTransition{
	Duration: 140 * time.Millisecond,
	Position: true,
	Enter:    &ui.Motion{Y: 4, Opacity: 0.8},
}

var nativeSettingReveal = ui.ElementTransition{
	Duration: nativeAppearanceMotion,
	Position: true,
	Enter:    &ui.Motion{Y: -4, Collapse: true},
	Exit:     &ui.Motion{Y: -4, Collapse: true},
}

func animateNativeChange(element ui.Element, key string, revision uint64, displayed *uint64) {
	if revision == 0 {
		return
	}
	if *displayed != revision {
		*displayed = revision
		element.Jump(key, 0.88)
	}
	if opacity := element.AnimateTo(key, 1, ui.Animation{Duration: nativeAppearanceMotion}); opacity < 1 {
		element.Opacity(opacity)
	}
}

func (n *nativeMain) view(c *ui.Context) {
	n.queueCountVisible = false
	hadEntryMenu := n.entryContext != nil
	if hadEntryMenu {
		n.entryContext.drawn = false
	}
	if n.shortcut != nil {
		n.shortcut.rendered, n.shortcut.focusInRow = false, false
	}
	preset := n.preset()
	kit := n.mainKit()
	kit.Apply(c)
	background := c.Theme().Background
	var surfaceOpacity *int
	if preset.SurfaceTint() != "" {
		opacity := n.currentSurfaceOpacity()
		surfaceOpacity = &opacity
	}
	var cornerRadius float32
	if runtime.GOOS == "linux" && n.themeBase() != "retro" {
		cornerRadius = float32(preset.Tokens().Radius)
	}
	if surfaceOpacity != nil || cornerRadius > 0 {
		// The renderer clears to this color before painting the clipped shell.
		palette := *c.Theme()
		palette.Background = ui.Color{}
		c.SetTheme(&palette)
	}
	n.list.List.Key = func(index int) any {
		if index >= 0 && index < n.history.Count() {
			return n.history.IDAt(index)
		}
		return nil
	}
	n.list.List.Label = func(index int) string {
		if index >= 0 && index < n.history.Count() {
			return nativeCardSummary(n.history.Row(index), n.language())
		}
		return ""
	}
	shell := ui.Box(c).Fill().Clip()
	if cornerRadius > 0 {
		shell.ClipInset(0, 0, 0, 0, cornerRadius)
	}
	queryFocused := false
	shell.Children(func() {
		hasBackground := n.drawBackground(c, preset.Tokens().Radius)
		if surfaceOpacity != nil {
			if n.windows11 && !hasBackground {
				background = preset.SystemBackdropBackground(*surfaceOpacity)
			} else {
				background = preset.WindowBackground(*surfaceOpacity)
			}
		}
		motion := time.Duration(-1)
		if n.surfaceOpacityDraft == nil && time.Now().Before(n.appearanceMotionUntil) {
			motion = nativeAppearanceMotion
		}
		main := ui.Column(c.Key("main-surface")).Absolute().Top(0).Right(0).Bottom(0).Left(0).
			Gap(6).Background(background).Radius(cornerRadius).
			Transition(ui.ElementTransition{Colors: true, Duration: motion})
		if n.preferences["app.show_app_border"] != "false" {
			main.Border(1, c.Theme().Border)
		}
		main.Children(func() {
			queryComposing := false
			displayPinned := n.preferenceController.Displayed(nil, "app.window_pinned", strconv.FormatBool(n.pinned)) == "true"
			pinIcon := "pin"
			if displayPinned {
				pinIcon = "unpin"
			}
			pinLabel := n.text("native_keep_on_top")
			if platform.NativeWayland() {
				pinLabel = n.text("wayland_keep_window_visible")
				if displayPinned {
					pinLabel = n.text("unpin")
				}
			}
			pin := uikit.HeaderAction{Icon: pinIcon, Label: pinLabel, Active: displayPinned, Run: n.togglePin,
				Disabled: n.preferenceUnavailable("app.window_pinned")}
			close := uikit.HeaderAction{Icon: "hide", Label: n.text("hide"), Run: n.hideWindow}
			header := uikit.HeaderOptions{Title: "DezirClip", Actions: []uikit.HeaderAction{pin}, Draggable: true}
			if n.showSettings {
				header.Title = n.text("settings")
				close.Run = n.closeSettings
				close.Label = n.text("common_close")
				close.Disabled = n.profile.Locked()
				header.Back = &uikit.HeaderAction{Icon: "back", Label: n.text("native_back"),
					Disabled: close.Disabled, Run: n.closeSettings}
			} else if n.showEmoji {
				header.Title = n.text("emoji_tab")
				header.Back = &uikit.HeaderAction{Icon: "back", Label: n.text("native_back"), Run: n.closeEmoji, Disabled: n.mutating}
			} else if n.tagLibrary != nil {
				header.Title = n.text("tag_manager", "Tag manager")
				header.Back = &uikit.HeaderAction{Icon: "back", Label: n.text("native_back"), Run: n.closeTagLibrary, Disabled: n.mutating}
			} else {
				header.Actions = append(header.Actions, uikit.HeaderAction{Icon: "clear", Label: n.text("clear_history"),
					Disabled: n.session == nil || n.mutating || n.history.Failed(), Run: n.openClearHistory})
				if n.preferences["app.tag_manager_enabled"] != "false" {
					header.Actions = append(header.Actions, uikit.HeaderAction{
						Icon: "tag", Label: n.text("tags"), Run: n.openTagLibrary, Disabled: n.mutating,
					})
				}
				if n.preferences["app.emoji_panel_enabled"] == "true" {
					header.Actions = append(header.Actions, uikit.HeaderAction{
						Icon: "emoji", Label: n.text("emoji_tab"), Run: n.openEmoji, Disabled: n.mutating,
					})
				}
				header.Actions = append(header.Actions, uikit.HeaderAction{Icon: "settings", Label: n.text("settings"), Run: n.openSettings})
				if n.focusSearch {
					n.temporarySearch = true
				}
				if n.preferences["app.show_search_box"] != "false" || n.temporarySearch || n.query != "" {
					header.Query, header.Placeholder, header.Filter = &n.query, n.text("search_placeholder", "Search clipboard…"), &n.kind
					header.QueryPopup = func(input ui.Element) { n.tagSuggestionsView(c, input) }
					header.Filters = []uikit.HeaderFilter{
						{ID: "text", Label: n.text("type_text")}, {ID: "image", Label: n.text("native_images")},
						{ID: "file", Label: n.text("native_files")}, {ID: "url", Label: n.text("type_url")},
						{ID: "code", Label: n.text("type_code")}, {ID: "video", Label: n.text("type_video")},
						{ID: "rich_text", Label: n.text("type_rich_text")},
					}
				}
			}
			header.Actions = append(header.Actions, close)
			if header.QueryPopup == nil {
				n.tagSuggestions.dismiss()
				n.tagSuggestions.focused = false
			}
			if header.Query != nil {
				header.FocusQuery = &n.focusSearch
				header.OnQueryEdit = func(composing bool) { queryComposing = composing }
				header.OnQueryKey = n.searchKey
				header.QueryFocus = func(focused bool) { queryFocused = focused }
			}
			kit.Header(c.Key("window-header"), header)
			width, _ := c.Size()
			n.settingsWide = width >= nativeSplitWidth
			if !n.settingsPaneVisible("about") {
				n.drawBackgroundUpdate(c, kit)
			}
			kit.WindowContent(c.Key("window-content"), func() {
				switch {
				case n.showSettings:
					n.settingsView(c, kit, surfaceOpacity)
				case n.showEmoji:
					n.emojiView(c)
				case n.tagLibrary != nil:
					n.tagLibraryView(c, kit, &queryFocused)
				default:
					n.editQuery(queryComposing)
					n.historyView(c, kit, width)
				}
			})
			n.sourceExclusions.FinishFrame()
			n.customPrivacyRules.FinishFrame()
			n.savePrivacyTexts(false)
			if n.notice != "" {
				ui.Text(c.Key("window-notice"), n.notice).Padding(4, 8).TextColor(c.Theme().TextMuted)
			}
			if n.history.Failed() && !n.historyCovered() {
				ui.Row(c.Key("service-unavailable")).Padding(8).AlignItems(ui.Center).Gap(8).Children(func() {
					ui.Text(c, n.text("native_service_unavailable")).Grow(1).TextColor(c.Theme().Danger)
					if n.mainKit().Button(c, uikit.ButtonOptions{Label: n.text("common_retry")}).Clicked() {
						n.prepare(n.resume)
					}
				})
			}
		})
	})
	if n.entryContext != nil && !n.entryContext.drawn {
		n.entryContext = nil
	}
	if n.menu.Active() {
		kit.ContextMenu(c, &n.menu, n.text("common_close"))
	} else if !hadEntryMenu && n.entryContext == nil {
		n.historyShortcuts(c, queryFocused)
	}
	if confirmation := n.history.ClearConfirmation(); confirmation != nil {
		open := true
		confirmNativeCommand(c.Key("clear-history-confirmation"), kit, &open, n.text("clear_confirm_title"), n.text("clear_confirm_message"),
			n.text("common_cancel"), n.text("common_confirm"), func() { n.clearHistory(confirmation) })
		if !open {
			n.history.CancelClear(confirmation)
		}
	}
	if n.tags != nil {
		n.tagEditorView(c, kit, n.tags)
	}
	if tags := n.tagLibrary; tags != nil {
		if tags.entryDelete != nil {
			n.tagEntryDeleteDialog(c, kit, tags)
		}
		if tags.dialog != nil {
			n.tagLibraryDialog(c, kit, tags)
		}
		if tags.batch.pending != nil {
			n.tagBatchDialog(c, kit, tags)
		}
	}
	if n.backup != nil {
		n.backupView(c, kit, n.backup)
	}
	if n.editor != nil {
		n.entryEditorView(c, kit, n.editor)
	}
	if n.qr != nil {
		n.qrView(c, kit, n.qr)
	}
	if n.privacyDialog != nil {
		n.privacyDialogView(c, kit, n.privacyDialog)
	}
	if form := n.shortcut; form != nil && form.open {
		// X11 may briefly move widget focus while releasing the captured shortcut.
		lostFocus := !form.received && form.focused && !form.focusInRow && !form.focus
		if !form.rendered || lostFocus {
			n.cancelShortcut()
		}
		form.focused = form.focusInRow
	}
	if reset := n.preferenceController.ResetConfirmation(); n.showSettings && reset != nil {
		open := true
		confirmNativeCommand(c.Key("reset-settings-confirmation"), kit, &open, n.text("reset_defaults"), n.text("reset_confirm"),
			n.text("common_cancel"), n.text("common_confirm"), func() { n.confirmSettingsReset(reset) })
		if !open {
			n.preferenceController.CancelReset(reset)
		}
	}
	if n.showSettings && n.winV.View(n.winVScope()).Confirming {
		open := true
		confirmNativeCommand(c.Key("restart-explorer-confirmation"), kit, &open, n.text("restart_explorer_title"), n.text("restart_explorer_confirm"),
			n.text("common_cancel"), n.text("common_confirm"), n.confirmWinV)
		if !open {
			n.winV.CancelConfirmation()
		}
	} else if !n.showSettings {
		n.winV.CancelConfirmation()
	}
	if candidate, confirming := n.updater.Confirmation(); n.settingsPaneVisible("about") && confirming {
		open := true
		confirmNativeCommand(c.Key("update-confirmation"), kit, &open, n.text("updater_confirm_title")+" v"+candidate.Version, n.text("updater_confirm_message"),
			n.text("updater_cancel"), n.text("updater_confirm_install"), func() { n.installUpdate(candidate) })
		if !open {
			n.updater.CancelConfirmation()
		}
	}
}

func confirmNativeCommand(c *ui.Context, kit uikit.Kit, open *bool, title, message, cancel, accept string, confirm func()) {
	kit.Confirmation(c, open, uikit.ConfirmationOptions{
		DialogViewOptions: uikit.DialogViewOptions{Title: title, Layout: uikit.ConfirmationDialog},
		Message:           message, CancelLabel: cancel, ConfirmLabel: accept,
		Confirm: func() { *open = false; confirm() },
	})
}

func (n *nativeMain) historyView(c *ui.Context, kit uikit.Kit, width float32) {
	if n.private {
		ui.Row(c.Key("privacy-session-status")).FillWidth().Gap(8).Padding(4, 8).AlignItems(ui.Center).Children(func() {
			ui.Text(c, n.text("privacy_session_active")).TextColor(c.Theme().TextMuted).Grow(1).Wrap()
			kit.Button(c, uikit.ButtonOptions{
				Label: n.text("privacy_session_end"), Disabled: n.session == nil || n.mutating,
			}).OnClick(func() { n.changePrivateSession(false) })
		})
	}
	if n.clipboardImport && !n.private {
		ui.Row(c.Key("foreground-clipboard-action")).FillWidth().Padding(4, 8).Children(func() {
			kit.Button(c, uikit.ButtonOptions{Label: n.text("wayland_import_clipboard"), Disabled: n.clipboardImporter.Pending() || n.session == nil}).
				OnClick(n.importForegroundClipboard)
		})
	}
	ui.Column(c).FillWidth().Grow(1).MinHeight(0).Children(func() {
		if n.preferences["app.show_app_border"] != "false" {
			width -= 2
		}
		n.historyRows(c, kit, width)
	})
}

func (n *nativeMain) historyRows(c *ui.Context, kit uikit.Kit, width float32) {
	generation := n.history.Generation()
	compact := n.preferences["app.compact_mode"] == "true"
	itemSize, tagSize := nativeItemSize.value(n.preferences), nativeTagSize.value(n.preferences)
	first, last := n.list.List.Visible()
	n.pruneProtectedRows(first, last)
	n.pruneOCRPreview(first, last)
	batch := n.activeTagBatch()
	reorderPins := batch == nil && n.canReorderVisiblePins()
	draggingPin := false
	var hovered protocol.DesktopEntry
	var hoverBounds ui.Rect
	initialSelection := n.history.SelectedIndex()
	n.listSelection = initialSelection
	n.list.List.Selected = &n.listSelection
	list := kit.HistoryListWithPageKey(c, &n.list, uikit.HistoryListOptions{
		Count: n.history.Count(), Label: n.text("native_clipboard_history"), EmptyLabel: n.text("no_records", "No clipboard entries"),
		LoadingLabel: n.text("common_loading", "Loading…"), MoreLabel: n.text("tag_load_more", "Load more…"), Loading: n.history.Reading(), HasMore: n.history.HasMore() && !n.history.Failed(),
		Compact:    compact,
		NoRowGap:   n.tagLibrary != nil,
		OnLoadMore: n.loadPage,
		Row: func(cell ui.ListRow) {
			if generation != n.history.Generation() || cell.Index >= n.history.Count() {
				return
			}
			row := n.history.Row(cell.Index)
			pinLabel := n.text("pin", "Pin entry")
			pinIcon := "pin"
			if row.IsPinned {
				pinLabel = n.text("unpin", "Unpin entry")
				pinIcon = "unpin"
			}
			actions := make([]uikit.HeaderAction, 0, 6)
			if nativeConcealed(row) {
				n.revealTaggedRow(row, generation)
			}
			protected := n.protectedBody(row)
			if batch != nil && n.disclosure.BatchAt(n.protectionScope(generation)) == nil {
				protected = nil
			}
			summary, placeholder := n.cardPresentation(row, protected)
			contentVisible := !nativeConcealed(row) || protected != nil
			if entryedit.SupportsKind(row.ContentType) && contentVisible {
				actions = append(actions, uikit.HeaderAction{Icon: "edit", Label: n.text("edit_item"),
					Disabled: !n.canOpenHistoryDialog(),
					Run:      func() { n.editHistoryEntry(row, generation) }})
			}
			if nativeConcealed(row) {
				actions = append(actions, n.protectedRowAction(row, generation))
			}
			actions = append(actions,
				uikit.HeaderAction{Icon: "open", Label: n.text("open"), Disabled: n.mutating || !contentVisible || row.Id <= 0,
					Run: func() { n.rowAction(row, generation, history.Open) }},
				uikit.HeaderAction{Icon: pinIcon, Label: pinLabel, Active: row.IsPinned, Disabled: n.mutating,
					Run: func() { n.rowAction(row, generation, history.TogglePin) }},
				uikit.HeaderAction{Icon: "tag", Label: n.text("native_edit_tags"), Active: len(row.Tags) != 0, Disabled: !n.canOpenHistoryDialog(),
					Run: func() { n.editTags(row, generation) }},
				uikit.HeaderAction{Icon: "hide", Label: n.text("delete", "Delete entry"), Disabled: n.mutating,
					Run: func() { n.requestRowDeletion(row, generation) }},
			)
			if batch != nil {
				focus := n.focusList && cell.Index == n.history.SelectedIndex()
				selectionLabel := summary
				if selectionLabel == "" {
					selectionLabel = placeholder
				}
				kit.SelectableHistoryCard(cell.Context, uikit.HistoryCardOptions{
					Source: row.SourceApp, Time: time.UnixMilli(row.Timestamp).Format("15:04"), Summary: summary,
					Placeholder: placeholder,
					Pinned:      row.IsPinned, Compact: compact, Concealed: !contentVisible,
					TextSize: float32(itemSize), Match: n.history.Filter().Query, Width: width,
					Rich:  n.cardRichText(row, protected),
					Media: n.cardBody(cell.Context, kit, row, protected, compact, float32(itemSize)),
					Tags:  n.cardTags(row.Tags), TagSize: float32(tagSize),
				}, controls.RowSelection{
					TargetLabel: selectionLabel,
					Label:       n.text("tag_select_entry") + ": " + selectionLabel,
					Checked:     batch.model.Includes(row.Id), Disabled: row.Id <= 0 || !n.tagBatchReady(batch),
					Focus: focus, OnToggle: func() { n.toggleTagBatchRow(batch, row.Id, generation) },
					OnNavigate: func(key ui.Key) { n.navigateTagBatchRow(cell.Index, key) },
				})
				if focus {
					n.focusList = false
				}
				return
			}
			status, details := n.cardOCR(cell.Context, kit, row, protected, generation)
			options := uikit.HistoryCardOptions{
				Source: row.SourceApp, Time: time.UnixMilli(row.Timestamp).Format("15:04"), Summary: summary,
				Placeholder: placeholder,
				Pinned:      row.IsPinned, Selected: cell.Selected(), Compact: compact, First: cell.Index == first,
				Match:        n.history.Filter().Query,
				Concealed:    !contentVisible,
				TextSize:     float32(itemSize),
				TagSize:      float32(tagSize),
				Tags:         n.cardTags(row.Tags),
				Width:        width,
				Rich:         n.cardRichText(row, protected),
				Media:        n.cardBody(cell.Context, kit, row, protected, compact, float32(itemSize)),
				MetaTrailing: status,
				Details:      details,
				Reorder:      n.pinReorderGrip(row, cell.Index, generation, reorderPins, func() { draggingPin = true }),
				Activate: func() {
					if n.fileGesture.takeClick(row.Id) {
						return
					}
					n.rowAction(row, generation, history.Paste)
					n.resetPreviewSelection()
				},
				Actions: actions,
			}
			var card ui.Element
			if n.tagLibrary != nil {
				card = kit.InsetHistoryCard(cell.Context, options)
			} else {
				card = kit.HistoryCard(cell.Context, options)
			}
			if reorderPins && row.Id > 0 && row.IsPinned {
				draggingPin = n.pinDropTarget(cell.Context, card, row, generation) || draggingPin
			}
			n.entryMenu(cell.Context, kit, card, row, generation)
			if nativeFileCard(row) && (!nativeConcealed(row) || protected != nil) {
				card.HandleInput(func(event ui.InputEvent) bool { return n.fileCardInput(event, row, generation) })
			}
			if card.Hovered() {
				hovered, hoverBounds = row, card.Bounds()
			}
			if cell.Selected() && n.keyboard {
				n.previewKeyboardRow(row, generation, card.Bounds())
			}
		},
	}, patterns.PageKey{Revision: generation, Position: uint64(n.history.Count())})
	if n.history.Count() != 0 {
		// A setting may change the layout while this list is behind Settings.
		animateNativeChange(list, "history-layout", n.historyLayoutRevision, &n.shownHistoryLayout)
	}
	list.TrackScroll(&n.historyScroll).HandleInput(func(event ui.InputEvent) bool {
		if batch != nil && n.tagBatchKey(batch, event) {
			return true
		}
		return n.historyWheel(event)
	})
	if reorderPins {
		_, over := ui.DragOver[nativePinSource](list)
		draggingPin = draggingPin || over
	}
	if draggingPin {
		n.hover.reset()
		n.closePreview()
	} else {
		n.hoverPreview(hovered, generation, hoverBounds)
	}
	// Rows can also dispatch selection directly through the keyboard adapter.
	if n.history.Generation() == generation && n.listSelection != initialSelection && n.history.SelectedIndex() == initialSelection {
		n.history.SelectIndex(n.listSelection)
	}
	if n.focusList && (batch == nil || n.history.SelectedIndex() < 0 || n.history.SelectedIndex() >= n.history.Count()) {
		list.Focus()
		n.focusList = false
	}
	if list.Submitted() && n.history.SelectedIndex() >= 0 && n.history.SelectedIndex() < n.history.Count() {
		n.activateSelectedHistory()
	}
	if first > 0 && !draggingPin && n.preferences["app.show_scroll_top_button"] != "false" {
		if kit.ScrollToTopButton(c, n.text("scroll_to_top", "Scroll to top")).Absolute().Right(16).Bottom(16).Clicked() {
			n.list.List.ScrollTo(0, ui.Start)
		}
	}
}
