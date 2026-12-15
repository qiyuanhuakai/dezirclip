package main

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/history"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/tagedit"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/taglibrary"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/controls"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/patterns"
)

type nativeTagLibrary struct {
	taglibrary.Navigation
	nameQuery                      string
	railCollapsed, focusRailSearch bool
	rail                           nativeTagRail
	dialog                         *nativeTagDialog
	entryDelete                    *nativeTagEntryDeletion
	batch                          nativeTagBatch
	view                           *nativeTagLibraryView
}

type nativeTagRail struct {
	query    string
	revision uint64
	matches  []string
}

type nativeTagLibraryView struct {
	query, name, selected *ui.Signal[string]
	collapsed, focus      *ui.Signal[bool]
	changed               *ui.Signal[uint64]
	catalog               *ui.Signal[nativeTagCatalogView]
	actions               *ui.Signal[nativeTagActionsView]
	reveal                ui.Element
}

type nativeTagCatalogView struct {
	revision                  uint64
	loading, failed, hasNames bool
}

type nativeTagActionsView struct {
	compact, revealing, managing, canReveal bool
}

func (n *nativeMain) tagCatalogView() nativeTagCatalogView {
	catalog := &n.tagCatalog
	return nativeTagCatalogView{revision: catalog.Revision(), loading: catalog.Loading(), failed: catalog.Failed(), hasNames: catalog.Snapshot().Len() > 0}
}

func (tags *nativeTagLibrary) actionsView(n *nativeMain) nativeTagActionsView {
	return nativeTagActionsView{
		compact:   n.preferences["app.compact_mode"] == "true",
		revealing: n.disclosure.BatchAt(n.protectionScope(n.history.Generation())) != nil,
		managing:  tags.batch.model.Enabled(),
		canReveal: tags.Selected != "" && !n.history.Reading() && !n.history.Failed() && n.history.Count() > 0,
	}
}

func (tags *nativeTagLibrary) syncView(n *nativeMain) {
	if tags.batch.model.Sync(n.history.Generation()) {
		tags.batch.notice, tags.batch.failed = n.text("tag_selection_changed"), false
		tags.publish()
	}
	if view := tags.view; view != nil {
		view.query.Set(tags.Query)
		view.name.Set(tags.nameQuery)
		view.selected.Set(tags.Selected)
		view.collapsed.Set(tags.railCollapsed)
		view.catalog.Set(n.tagCatalogView())
		scope := n.protectionScope(n.history.Generation())
		if n.disclosure.HasBatch() && n.disclosure.BatchAt(scope) == nil {
			n.clearProtectedRows()
		}
		view.actions.Set(tags.actionsView(n))
	}
}

func (tags *nativeTagLibrary) publish() {
	if tags.view != nil {
		tags.view.changed.Notify()
	}
}

func (tags *nativeTagLibrary) watch() {
	if tags.view != nil {
		tags.view.changed.Get()
	}
}

func (n *nativeMain) tagActionBusy() bool {
	if n.presentation != nil {
		return n.presentation.chrome.Get().busy
	}
	return n.mutating
}

func (rail *nativeTagRail) names(query string, catalog *taglibrary.Catalog) []string {
	if rail.query != query || rail.revision != catalog.Revision() {
		rail.query, rail.revision = query, catalog.Revision()
		rail.matches = slices.DeleteFunc(slices.Collect(catalog.Snapshot().Names()), func(name string) bool {
			return !taglibrary.MatchesName(name, query)
		})
	}
	return rail.matches
}

type nativeTagDialog struct {
	form    *tagedit.CatalogForm
	open    *ui.Signal[bool]
	value   *ui.Signal[string]
	changed *ui.Signal[uint64]
}

type nativeTagEntryDeletion struct {
	ref  history.EntryRef
	open *ui.Signal[bool]
}

func (n *nativeMain) historyQuery() string {
	if n.tagLibrary != nil {
		return n.tagLibrary.Query
	}
	return n.query
}

func (n *nativeMain) hasHistoryDialog() bool {
	return n.tags != nil || n.editor != nil || n.qr != nil || n.privacyDialog != nil ||
		n.tagLibrary != nil && (n.tagLibrary.dialog != nil || n.tagLibrary.entryDelete != nil || n.tagLibrary.batch.pending != nil)
}

func (n *nativeMain) openTagLibrary() {
	if n.session == nil || n.history.State().ServiceInstanceId == "" || n.mutating {
		return
	}
	n.tagLibrary = &nativeTagLibrary{Navigation: taglibrary.Open()}
	n.tagSuggestions.dismiss()
	if n.selectInitialTag() {
		n.editQuery(false)
	} else {
		n.resetPreviewSelection()
		n.loadTagCatalog()
	}
}

func (n *nativeMain) selectInitialTag() bool {
	return n.tagLibrary != nil && n.tagLibrary.ChooseInitial(&n.tagCatalog)
}

// Reflow retires reads even when deletion only shrinks the current tag query.
func (n *nativeMain) retainTagViewAfterDeletion(previous uint64, removed map[int64]struct{}) {
	tags := n.tagLibrary
	if tags == nil {
		return
	}
	current := n.history.Generation()
	for _, key := range n.disclosure.RetainAfterDeletion(n.protectionScope(previous), n.protectionScope(current), removed) {
		n.closeProtectedMedia(key)
	}
	tags.batch.model.RemoveKnown(previous, current, removed)
}

func (n *nativeMain) closeTagLibrary() {
	n.tagLibrary = nil
	n.editQuery(false)
}

func (n *nativeMain) tagLibraryView(c *ui.Context, toolbar *patterns.Toolbar, queryFocused *bool) {
	tags := n.tagLibrary
	if tags == nil {
		return
	}
	if !n.tagCatalog.Fresh() && !n.tagCatalog.Failed() {
		n.loadTagCatalog()
	}
	view := &nativeTagLibraryView{
		query: ui.NewSignal(tags.Query), name: ui.NewSignal(tags.nameQuery), selected: ui.NewSignal(tags.Selected),
		collapsed: ui.NewSignal(tags.railCollapsed), focus: ui.NewSignal(n.focusSearch), changed: ui.NewSignal(uint64(0)),
		catalog: ui.NewSignal(n.tagCatalogView()), actions: ui.NewSignal(tags.actionsView(n)),
	}
	tags.view = view
	n.focusSearch = false
	ui.OnCleanup(func() {
		if tags.view == view {
			tags.view = nil
			*queryFocused = false
		}
	})
	ui.Watch(view.query.Get, func(query, _ string) {
		if n.tagLibrary == tags && tags.Query != query {
			tags.Query = query
			n.editQuery(false)
			n.syncNativeView()
		}
	})
	ui.Watch(view.name.Get, func(name, _ string) {
		if n.tagLibrary == tags {
			tags.nameQuery = name
		}
	})
	ui.Watch(view.selected.Get, func(name, _ string) { n.chooseLibraryTag(tags, name) })
	size := c.Size()
	const gap, padding = 8, 8
	ui.DynamicOn(func() bool { return size.Get().Width >= nativeSplitWidth }, func(wide bool) {
		contentFocus, railFocus, pickerOpen := false, false, false
		updateFocus := func() { *queryFocused = contentFocus || railFocus || pickerOpen }
		contents := func() {
			n.tagLibraryControls(c, toolbar, tags, wide, func(open bool) { pickerOpen = open; updateFocus() })
			field := toolbar.NavigationSearch(c, patterns.NavigationSearchOptions{
				Placement: patterns.ContentSearch, Query: view.query, Label: n.text("tag_content_search", "Search tagged entries…"),
				ClearLabel: n.text("tag_clear_search", "Clear search"), OnKey: n.searchKey,
				DisabledWhen: func() bool { return view.selected.Get() == "" },
			})
			field.OnFocus(func(focused bool) {
				contentFocus = focused
				updateFocus()
			})
			ui.Watch(view.focus.Get, func(focus, _ bool) {
				if focus && view.selected.Get() != "" {
					field.Focus()
					view.focus.Set(false)
				}
			})
			ui.Show(func() bool { return view.selected.Get() != "" }, func() {
				n.tagBatchToolbar(c, toolbar, tags)
				historyWidth := func() float32 {
					width := size.Get().Width
					if wide {
						width -= nativeTagRailWidth(view.collapsed.Get()) + gap + 2*padding
					}
					return width
				}
				n.historyView(c, toolbar, historyWidth)
			})
		}
		if !wide {
			ui.Column().Style(style.Width(style.Fill), style.Grow(1), style.MinHeight(0), style.Gap(5)).Children(contents)
			return
		}
		ui.Row().Style(style.Width(style.Fill), style.Grow(1), style.MinHeight(0), style.Gap(gap),
			style.Padding(0, padding, padding), style.Align(style.Stretch)).Children(func() {
			n.tagLibraryRail(c, toolbar, tags, func(focused bool) { railFocus = focused; updateFocus() })
			ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Height(style.Fill), style.MinHeight(0), style.Gap(5)).Children(contents)
		})
	})
}

func nativeTagRailWidth(collapsed bool) float32 {
	if collapsed {
		return 42
	}
	return 150
}

func (n *nativeMain) chooseLibraryTag(tags *nativeTagLibrary, name string) {
	if n.tagLibrary != tags || name == "" || tags.Selected == name {
		return
	}
	tags.Selected = name
	n.editQuery(false)
	n.syncNativeView()
}

func (n *nativeMain) tagLibraryRail(c *ui.Context, toolbar *patterns.Toolbar, tags *nativeTagLibrary, focus func(bool)) {
	view := tags.view
	setCollapsed := func(collapsed bool) { tags.railCollapsed = collapsed; view.collapsed.Set(collapsed) }
	ui.Column().Style(style.Width(func() float32 { return nativeTagRailWidth(view.collapsed.Get()) }),
		style.Shrink(0), style.MinHeight(0), style.Gap(4)).Children(func() {
		ui.DynamicOn(view.collapsed.Get, func(collapsed bool) {
			icon, toggle := controls.Glyph("ChevronLeft"), n.text("tag_collapse_navigation")
			if collapsed {
				icon, toggle = controls.Glyph("ChevronRight"), n.text("tag_expand_navigation")
			}
			ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Justify(style.SpaceBetween)).Children(func() {
				toolbar.NavigationButton(c, patterns.ToolbarAction{Icon: icon, Label: toggle}).OnClick(func() { setCollapsed(!collapsed) })
				if !collapsed {
					n.tagRailAdd(c, toolbar, tags)
				}
			})
			if collapsed {
				toolbar.NavigationButton(c, patterns.ToolbarAction{Icon: controls.Glyph("Search"), Label: n.text("tag_search_label")}).OnClick(func() {
					n.focusForInteraction()
					tags.focusRailSearch, n.focusList = true, false
					setCollapsed(false)
				})
				return
			}
			field := toolbar.NavigationSearch(c, patterns.NavigationSearchOptions{Placement: patterns.RailSearch, Query: view.name, Label: n.text("tag_search_label", "Find a tag")})
			field.OnFocus(focus)
			if tags.focusRailSearch {
				tags.focusRailSearch = false
				field.AutoFocus()
			}
			ui.OnCleanup(func() { focus(false) })
		})
		n.tagRailChoices(c, toolbar, tags)
		ui.Show(view.collapsed.Get, func() { n.tagRailAdd(c, toolbar, tags) })
	})
}

func (n *nativeMain) tagRailChoices(c *ui.Context, toolbar *patterns.Toolbar, tags *nativeTagLibrary) {
	view := tags.view
	names := func() []string {
		view.catalog.Get()
		return tags.rail.names(strings.TrimSpace(view.name.Get()), &n.tagCatalog)
	}
	appearance := c.Theme()
	listTheme := *appearance
	listTheme.Accent, listTheme.SurfaceHover, listTheme.AccentText = style.Transparent, style.Transparent, appearance.Text
	ui.Themed(&listTheme).Style(style.Grow(1), style.MinHeight(0), style.Background(style.Transparent)).Children(func() {
		list := ui.List(names, func(name string) string { return name }, func(name string, _ ui.ListRow) {
			ui.Themed(appearance).Style(style.Background(style.Transparent)).Children(func() {
				ui.Dynamic(func() {
					view.catalog.Get()
					choice := patterns.PickerItem{Label: name, Detail: strconv.FormatUint(n.tagCatalog.Snapshot().Count(name), 10)}
					toolbar.RailChoice(c, choice, view.selected.Get() == name, view.collapsed.Get()).
						OnClick(func() { n.chooseLibraryTag(tags, name) })
				})
			})
		}).Style(style.Width(style.Fill), style.Grow(1), style.MinHeight(0), style.Gap(4)).Label(n.text("tags"))
		list.Select(view.selected).RowLabel(func(name string) string { return name }).OnActivate(func(name string) { n.chooseLibraryTag(tags, name) })
		ui.Watch(view.name.Get, func(_, _ string) { list.ScrollTo(0, style.Start) })
	})
}

func (n *nativeMain) tagRailAdd(c *ui.Context, toolbar *patterns.Toolbar, tags *nativeTagLibrary) {
	toolbar.NavigationButton(c, patterns.ToolbarAction{Icon: controls.Glyph("Plus"), Label: n.text("tag_create")}).Disabled(n.tagActionBusy).
		OnClick(func() { n.startTagDialog(tags, tagedit.Create) })
}

func (n *nativeMain) tagLibraryControls(c *ui.Context, toolbar *patterns.Toolbar, tags *nativeTagLibrary, wide bool, pickerFocus func(bool)) {
	view := tags.view
	toolbar.Navigation(c, func() {
		if wide {
			ui.DynamicOn(view.selected.Get, func(label string) {
				if label == "" {
					label = n.text("tags")
				}
				toolbar.NavigationTitle(c, controls.Glyph("Tag"), label)
			})
			return
		}
		type pickerState struct {
			revision uint64
			busy     bool
		}
		ui.DynamicOn(func() pickerState { return pickerState{view.catalog.Get().revision, n.tagActionBusy()} }, func(state pickerState) {
			snapshot := n.tagCatalog.Snapshot()
			options := make([]patterns.PickerChoice, 0, snapshot.Len())
			for name := range snapshot.Names() {
				options = append(options, patterns.PickerChoice{ID: name,
					PickerItem: patterns.PickerItem{Label: name, Detail: strconv.FormatUint(snapshot.Count(name), 10)}})
			}
			var create func()
			if !state.busy {
				create = func() { n.startTagDialog(tags, tagedit.Create) }
			}
			_, open := toolbar.NavigationPicker(c, patterns.NavigationPickerOptions{Icon: controls.Glyph("Tag"),
				Label: n.text("tags"), SearchLabel: n.text("tag_search_label"), CreateLabel: n.text("tag_create"),
				EmptyLabel: n.text("tag_no_matching_tags"), Selected: view.selected.Get, Choices: options, OnCreate: create,
				Match: func(choice patterns.PickerChoice, query string) bool {
					return taglibrary.MatchesName(choice.Label, query)
				},
				OnChoose: func(name string) { n.chooseLibraryTag(tags, name) },
			})
			ui.Watch(open.Get, func(value, _ bool) {
				if value {
					n.focusForInteraction()
				}
				pickerFocus(value)
			})
			ui.OnCleanup(func() { pickerFocus(false) })
		})
	}, nil, func() {
		ui.Dynamic(func() {
			actions, selected, busy := view.actions.Get(), view.selected.Get() != "", n.tagActionBusy()
			layoutIcon, layoutLabel := controls.Glyph("ListCollapse"), n.text("tag_mode_simple", "Compact view")
			if actions.compact {
				layoutIcon, layoutLabel = controls.Glyph("List"), n.text("tag_mode_detailed", "Detailed view")
			}
			manageIcon, manageLabel := controls.Glyph("ListChecks"), n.text("tag_manage")
			if actions.managing {
				manageIcon, manageLabel = controls.Glyph("Check"), n.text("tag_manage_done")
			}
			revealIcon, revealLabel := controls.Glyph("Eye"), n.text("tag_reveal_all")
			if actions.revealing {
				revealIcon, revealLabel = controls.Glyph("EyeOff"), n.text("tag_hide_all")
			}
			makeButton := func(action patterns.ToolbarAction) ui.Element {
				action.Run = n.viewAction(action.Run)
				return toolbar.NavigationButton(c, action)
			}
			makeButton(patterns.ToolbarAction{Icon: layoutIcon, Label: layoutLabel, Active: actions.compact, Disabled: busy, Run: func() {
				n.saveSetting("app.compact_mode", fmt.Sprint(!actions.compact))
			}})
			view.reveal = makeButton(patterns.ToolbarAction{Icon: revealIcon, Label: revealLabel, Active: actions.revealing, Disabled: busy || !actions.canReveal, Run: func() {
				n.setTagDisclosure(tags, !actions.revealing)
			}})
			makeButton(patterns.ToolbarAction{Icon: manageIcon, Label: manageLabel, Active: actions.managing, Disabled: !selected || busy, Run: func() {
				if !actions.revealing {
					n.clearProtectedRows()
				}
				tags.batch = nativeTagBatch{}
				tags.batch.model.SetEnabled(!actions.managing, n.history.Generation())
				tags.publish()
				n.resetPreviewInteraction()
				n.syncHistoryView()
			}})
			makeButton(patterns.ToolbarAction{Icon: controls.Glyph("Plus"), Label: n.text("add_item", "Add entry"), Disabled: !selected || busy || actions.managing,
				Run: func() { n.addHistoryEntry(tags.Selected) }})
			toolbar.NavigationMenu(c, &n.menu, patterns.ToolbarAction{Icon: controls.Glyph("Ellipsis"), Label: n.text("tag_actions", "Tag actions"),
				Disabled: !selected || actions.managing || busy}, func() []controls.ContextAction {
				sort, sortLabel := "count", n.text("sort_usage")
				if tags.Sort == "count" {
					sort, sortLabel = "time", n.text("sort_time")
				}
				edit := !tagedit.IsReserved(tags.Selected)
				return []controls.ContextAction{
					{Label: sortLabel, Run: n.viewAction(func() { tags.Sort = sort; n.editQuery(false) })},
					{Label: n.text("tag_rename"), Disabled: !edit, Run: func() { n.startTagDialog(tags, tagedit.Rename) }},
					{Label: n.text("tag_remove"), Disabled: !edit, Run: func() { n.startTagDialog(tags, tagedit.Remove) }},
				}
			})
		})
	})
	ui.Show(func() bool { return view.catalog.Get().failed }, func() {
		n.mainInputs().Button(c, controls.CommandOptions{Label: n.text("common_retry", "Retry loading tags")}).OnClick(n.viewAction(n.loadTagCatalog))
	})
	ui.Show(func() bool { return !view.catalog.Get().failed && view.selected.Get() == "" }, func() {
		ui.Text(func() string {
			catalog := view.catalog.Get()
			if catalog.loading {
				return n.text("common_loading", "Loading tags…")
			}
			if catalog.hasNames {
				return n.text("tag_select_hint", "Select a tag to see its items")
			}
			return n.text("tag_library_empty", "No tags")
		}).Style(style.TextColor(style.Palette.TextMuted), style.Padding(8))
	})
}

func (n *nativeMain) requestRowDeletion(row protocol.DesktopEntry, generation uint64) {
	tags := n.tagLibrary
	if tags == nil {
		n.rowAction(row, generation, history.Delete)
		return
	}
	ref := n.history.Reference(row.Id, generation)
	if !n.canOpenHistoryDialog() || !n.history.IsCurrent(ref) || tags.batch.model.Enabled() {
		return
	}
	n.resetPreviewInteraction()
	tags.entryDelete = &nativeTagEntryDeletion{ref: ref, open: ui.NewSignal(true)}
	n.syncNativeView()
}

func (n *nativeMain) closeTagEntryDeletion(tags *nativeTagLibrary, dialog *nativeTagEntryDeletion) {
	if n.tagLibrary == tags && tags.entryDelete == dialog {
		tags.entryDelete = nil
		dialog.open.Set(false)
		n.syncNativeView()
	}
}

func (n *nativeMain) tagEntryDeleteDialog(c *ui.Context, kit *patterns.Dialogs, tags *nativeTagLibrary) {
	dialog := tags.entryDelete
	ui.Watch(dialog.open.Get, func(open, _ bool) {
		if !open {
			n.closeTagEntryDeletion(tags, dialog)
		}
	})
	n.nativeConfirmation(c, kit, dialog.open, patterns.EditorDialog, controls.ConfirmationOptions{
		DialogOptions: controls.DialogOptions{Title: n.text("confirm_delete"), Busy: n.tagActionBusy},
		CloseLabel:    n.text("common_close"), Message: n.text("confirm_delete_desc"),
		CancelLabel: n.text("common_cancel"), ConfirmLabel: n.text("common_delete"),
		OnConfirm: func() { n.confirmTagEntryDelete(tags, dialog) },
	})
}

func (n *nativeMain) confirmTagEntryDelete(tags *nativeTagLibrary, dialog *nativeTagEntryDeletion) {
	if n.tagLibrary != tags || tags.entryDelete != dialog || !dialog.open.Peek() || n.mutating {
		return
	}
	n.closeTagEntryDeletion(tags, dialog)
	if !n.history.IsCurrent(dialog.ref) {
		n.notice = n.text("tag_selection_changed")
		n.syncNativeView()
		return
	}
	n.startRowAction(dialog.ref, history.Delete, false, true, nil)
	n.syncNativeView()
}

func (n *nativeMain) startTagDialog(tags *nativeTagLibrary, action tagedit.Action) {
	if n.tagLibrary != tags || !n.canOpenHistoryDialog() {
		return
	}
	if form := tagedit.NewCatalogForm(n.history.State(), action, tags.Selected); form != nil {
		n.resetPreviewSelection()
		tags.dialog = &nativeTagDialog{form: form, open: ui.NewSignal(true), value: ui.NewSignal(form.Value), changed: ui.NewSignal(uint64(0))}
		n.syncNativeView()
	}
}

func (n *nativeMain) closeTagDialog(tags *nativeTagLibrary, dialog *nativeTagDialog) {
	if n.tagLibrary == tags && tags.dialog == dialog {
		tags.dialog = nil
		dialog.open.Set(false)
		n.syncNativeView()
	}
}

func (n *nativeMain) tagLibraryDialog(c *ui.Context, kit *patterns.Dialogs, tags *nativeTagLibrary) {
	dialog := tags.dialog
	form := dialog.form
	if !form.BoundTo(n.history.State(), tags.Selected) {
		n.closeTagDialog(tags, dialog)
		return
	}
	ui.Watch(dialog.open.Get, func(open, _ bool) {
		if !open {
			n.closeTagDialog(tags, dialog)
		}
	})
	title, confirm := n.text("tag_create"), n.text("native_create")
	switch form.Action() {
	case tagedit.Rename:
		title, confirm = n.text("tag_rename"), n.text("common_save")
	case tagedit.Remove:
		title, confirm = n.text("tag_remove"), n.text("tag_remove", "Remove")
	}
	kit.DialogView(c, dialog.open, patterns.DialogViewOptions{Title: title, CloseLabel: n.text("common_close"), Busy: n.tagActionBusy}, func() {
		if form.Action() == tagedit.Remove {
			message := n.text("native_remove_tag_message")
			ui.Text(strings.ReplaceAll(message, "{tag}", form.Original())).Style(style.Wrap(true))
		} else {
			input := kit.NameField(c, dialog.value, n.text("tag_name"), n.tagActionBusy)
			controls.RequestDialogFocus(input.Element)
		}
		message := func() string { dialog.changed.Get(); return n.tagEditMessage(form.Feedback()) }
		ui.Text(message).Style(style.TextColor(c.Theme().Danger), style.Wrap(true)).
			Hidden(func() bool { return message() == "" })
		ui.Row().Style(style.Justify(style.End)).Children(func() {
			disabled := func() bool {
				return n.tagActionBusy() || form.Action() != tagedit.Remove && strings.TrimSpace(dialog.value.Get()) == ""
			}
			kit.Button(c, controls.CommandOptions{Label: confirm}).Disabled(disabled).
				OnClick(func() { n.commitTagDialog(tags, dialog) })
		})
	}, nil)
}

func (n *nativeMain) commitTagDialog(tags *nativeTagLibrary, dialog *nativeTagDialog) {
	if n.session == nil || n.mutating || n.tagLibrary != tags || tags.dialog != dialog || !dialog.open.Peek() {
		return
	}
	form := dialog.form
	if !form.BoundTo(n.history.State(), tags.Selected) {
		n.closeTagDialog(tags, dialog)
		return
	}
	form.Value = dialog.value.Peek()
	change, existing := form.Begin(n.history.State(), tags.Selected, slices.Collect(n.tagCatalog.Snapshot().Names()))
	if existing != "" {
		tags.Selected, tags.nameQuery = existing, ""
		n.editQuery(false)
		n.closeTagDialog(tags, dialog)
	}
	if change == nil {
		dialog.changed.Notify()
		return
	}
	session, library := n.session, n.library
	n.mutating = true
	n.syncNativeView()
	go func() {
		ctx, cancel := context.WithTimeout(session, 5*time.Second)
		defer cancel()
		err := library.EditTag(ctx, string(change.Action), change.Name, change.NewName, change.Scope)
		n.update(session, func() {
			n.mutating = false
			if n.tagLibrary != tags || tags.dialog != dialog || !dialog.open.Peek() {
				return
			}
			if !form.Finish(change, n.history.State(), tags.Selected, err) {
				dialog.changed.Notify()
				return
			}
			switch change.Action {
			case tagedit.Create:
				tags.Selected, tags.nameQuery = change.Name, ""
			case tagedit.Rename:
				tags.Selected, tags.nameQuery = change.NewName, ""
			case tagedit.Remove:
				tags.Selected, tags.Query = "", ""
			}
			n.editQuery(false)
			n.closeTagDialog(tags, dialog)
			n.tagCatalog.Invalidate()
			n.loadTagCatalog()
		})
	}()
}
