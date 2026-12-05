package main

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/history"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/tagedit"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/taglibrary"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/controls"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/patterns"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/uikit"
)

type nativeTagLibrary struct {
	taglibrary.Navigation
	nameQuery                      string
	railCollapsed, focusRailSearch bool
	rail                           nativeTagRail
	dialog                         *nativeTagDialog
	entryDelete                    *nativeTagEntryDeletion
	batch                          nativeTagBatch
}

type nativeTagRail struct {
	list     ui.ListState
	index    int
	query    string
	revision uint64
	matches  []string
}

func (rail *nativeTagRail) names(query string, catalog *taglibrary.Catalog) []string {
	if rail.query != query || rail.revision != catalog.Revision() {
		rail.query, rail.revision = query, catalog.Revision()
		rail.matches = slices.DeleteFunc(slices.AppendSeq(rail.matches[:0], catalog.Snapshot().Names()), func(name string) bool {
			return !uikit.MatchesTagName(name, query)
		})
	}
	return rail.matches
}

type nativeTagDialog struct {
	form        *tagedit.CatalogForm
	open, focus bool
}

type nativeTagEntryDeletion struct {
	ref  history.EntryRef
	open bool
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

func (n *nativeMain) tagLibraryView(c *ui.Context, kit uikit.Kit, queryFocused *bool) {
	tags := n.tagLibrary
	const gap, padding = 8, 8
	width, _ := c.Size()
	historyWidth := width
	if width >= nativeSplitWidth {
		historyWidth -= nativeTagRailWidth(tags.railCollapsed) + gap + 2*padding
	}
	contents := func() {
		n.tagLibraryControls(c, kit, tags, queryFocused)
		field := kit.TagSearch(c, uikit.TagSearchOptions{
			Variant: uikit.TagContentsSearch, Query: &tags.Query, Label: n.text("tag_content_search", "Search tagged entries…"),
			ClearLabel: n.text("tag_clear_search", "Clear search"), OnKey: n.searchKey, Disabled: tags.Selected == "",
		})
		if tags.Selected == "" {
			return
		}
		if n.focusSearch {
			field.Focus()
			n.focusSearch = false
		}
		*queryFocused = *queryFocused || field.Focused()
		n.editQuery(field.Composing())
		n.tagBatchToolbar(c, kit, tags)
		n.historyView(c, kit, historyWidth)
	}
	if width < nativeSplitWidth {
		ui.Column(c).FillWidth().Grow(1).MinHeight(0).Gap(5).Children(contents)
		return
	}
	ui.Row(c).FillWidth().Grow(1).MinHeight(0).Gap(gap).Padding(0, padding, padding).AlignItems(ui.Stretch).Children(func() {
		n.tagLibraryRail(c, kit, tags, queryFocused)
		ui.Column(c).Grow(1).MinWidth(0).FillHeight().MinHeight(0).Gap(5).Children(contents)
	})
}

func nativeTagRailWidth(collapsed bool) float32 {
	if collapsed {
		return 42
	}
	return 150
}

func (n *nativeMain) tagLibraryRail(c *ui.Context, kit uikit.Kit, tags *nativeTagLibrary, queryFocused *bool) {
	width := nativeTagRailWidth(tags.railCollapsed)
	icon, toggle := "back", n.text("tag_collapse_navigation")
	if tags.railCollapsed {
		icon, toggle = "forward", n.text("tag_expand_navigation")
	}
	ui.Column(c).Width(width).Shrink(0).MinHeight(0).Gap(4).Children(func() {
		ui.Row(c).FillWidth().AlignItems(ui.Center).Justify(ui.SpaceBetween).Children(func() {
			if kit.TagToolbarButton(c, uikit.HeaderAction{Icon: icon, Label: toggle}).Clicked() {
				tags.railCollapsed = !tags.railCollapsed
				c.Invalidate()
			}
			if !tags.railCollapsed {
				n.tagRailAdd(c, kit, tags)
			}
		})
		if tags.railCollapsed {
			if kit.TagToolbarButton(c, uikit.HeaderAction{Icon: "search", Label: n.text("tag_search_label")}).Clicked() {
				tags.railCollapsed, tags.focusRailSearch = false, true
				n.focusList = false
				c.Invalidate()
			}
		} else {
			field := kit.TagSearch(c, uikit.TagSearchOptions{Variant: uikit.TagRailSearch,
				Query: &tags.nameQuery, Label: n.text("tag_search_label", "Find a tag")})
			if tags.focusRailSearch {
				tags.focusRailSearch = !field.Focused()
				if tags.focusRailSearch {
					field.Focus()
					c.Invalidate()
				}
			}
			*queryFocused = field.Focused()
		}
		n.tagRailChoices(c, kit, tags)
		if tags.railCollapsed {
			n.tagRailAdd(c, kit, tags)
		}
	})
}

func (n *nativeMain) tagRailChoices(c *ui.Context, kit uikit.Kit, tags *nativeTagLibrary) {
	rail := &tags.rail
	query := strings.TrimSpace(tags.nameQuery)
	if rail.query != query {
		rail.list.ScrollTo(0, ui.Start)
	}
	names := rail.names(query, &n.tagCatalog)
	if rail.list.Selected == nil {
		rail.index = slices.Index(names, tags.Selected)
		rail.list.Selected = &rail.index
	}
	rail.list.Key = func(index int) any { return names[index] }
	rail.list.Label = func(index int) string { return names[index] }
	selectTag := func(index int) {
		if index >= 0 && index < len(names) && tags.Selected != names[index] {
			tags.Selected = names[index]
			n.editQuery(false)
		}
	}

	appearance := c.Theme()
	listTheme := *appearance
	listTheme.Accent, listTheme.SurfaceHover, listTheme.AccentText = ui.Color{}, ui.Color{}, appearance.Text
	c.SetTheme(&listTheme)
	list := ui.List(c, &rail.list, len(names)).FillWidth().Grow(1).MinHeight(0).Gap(4).Label(n.text("tags"))
	list.Rows(func(row ui.ListRow) {
		row.Context.SetTheme(appearance)
		name := names[row.Index]
		choice := uikit.TagChoice{ID: name, Label: name, Count: n.tagCatalog.Snapshot().Count(name)}
		if kit.TagRailChoice(row.Context, choice, tags.Selected == name, tags.railCollapsed).Clicked() {
			rail.list.Choose(row.Index)
			selectTag(row.Index)
		}
		row.Context.SetTheme(&listTheme)
	})
	c.SetTheme(appearance)
	if list.Changed() || list.Submitted() {
		selectTag(rail.index)
	}
}

func (n *nativeMain) tagRailAdd(c *ui.Context, kit uikit.Kit, tags *nativeTagLibrary) {
	if kit.TagToolbarButton(c, uikit.HeaderAction{Icon: "add", Label: n.text("tag_create"), Disabled: n.mutating}).Clicked() {
		n.startTagDialog(tags, tagedit.Create)
	}
}

func (n *nativeMain) tagLibraryControls(c *ui.Context, kit uikit.Kit, tags *nativeTagLibrary, queryFocused *bool) {
	catalog := &n.tagCatalog
	if !catalog.Fresh() && !catalog.Failed() {
		n.loadTagCatalog()
	}
	width, _ := c.Size()
	selected := tags.Selected != ""
	scope := n.protectionScope(n.history.Generation())
	if n.disclosure.HasBatch() && n.disclosure.BatchAt(scope) == nil {
		n.clearProtectedRows()
	}
	compact := n.preferences["app.compact_mode"] == "true"
	layoutIcon, layoutLabel := "collapse", n.text("tag_mode_simple", "Compact view")
	if compact {
		layoutIcon, layoutLabel = "list", n.text("tag_mode_detailed", "Detailed view")
	}
	manageIcon, manageLabel := "manage", n.text("tag_manage")
	if tags.batch.model.Enabled() {
		manageIcon, manageLabel = "done", n.text("tag_manage_done")
	}
	revealIcon, revealLabel := "reveal", n.text("tag_reveal_all")
	revealing := n.disclosure.BatchAt(scope) != nil
	if revealing {
		revealIcon, revealLabel = "conceal", n.text("tag_hide_all")
	}
	kit.TagToolbar(c, func() {
		if width >= nativeSplitWidth {
			label := tags.Selected
			if label == "" {
				label = n.text("tags")
			}
			kit.TagToolbarTitle(c, label)
			return
		}
		snapshot := catalog.Snapshot()
		options := make([]patterns.PickerChoice, 0, snapshot.Len())
		for name := range snapshot.Names() {
			options = append(options, patterns.PickerChoice{ID: name,
				PickerItem: patterns.PickerItem{Label: name, Detail: strconv.FormatUint(snapshot.Count(name), 10)}})
		}
		var create func()
		if !n.mutating {
			create = func() { n.startTagDialog(tags, tagedit.Create) }
		}
		_, pickerOpen := kit.LibraryPicker(c, uikit.LibraryPickerOptions{
			Label: n.text("tags"), SearchLabel: n.text("tag_search_label"), CreateLabel: n.text("tag_create"),
			EmptyLabel: n.text("tag_no_matching_tags"), Selected: tags.Selected, Choices: options, OnCreate: create,
			Match: func(choice patterns.PickerChoice, query string) bool {
				return uikit.MatchesTagName(choice.Label, query)
			},
			OnChoose: func(name string) {
				tags.Selected = name
				n.editQuery(false)
			},
		})
		*queryFocused = *queryFocused || pickerOpen
	}, []uikit.HeaderAction{
		{Icon: layoutIcon, Label: layoutLabel, Active: compact, Disabled: n.mutating, Run: func() {
			n.saveSetting("app.compact_mode", fmt.Sprint(!compact))
		}},
		{Icon: revealIcon, Label: revealLabel, Active: revealing,
			Disabled: !selected || n.mutating || n.history.Reading() || n.history.Failed() || n.history.Count() == 0,
			Run: func() {
				n.clearProtectedRows()
				if !revealing {
					n.disclosure.StartBatch(n.protectionScope(n.history.Generation()))
				}
			}},
		{Icon: manageIcon, Label: manageLabel, Active: tags.batch.model.Enabled(), Disabled: !selected || n.mutating, Run: func() {
			if !revealing {
				n.clearProtectedRows()
			}
			enabled := !tags.batch.model.Enabled()
			tags.batch = nativeTagBatch{}
			tags.batch.model.SetEnabled(enabled, n.history.Generation())
			n.resetPreviewInteraction()
		}},
		{Icon: "add", Label: n.text("add_item", "Add entry"), Disabled: !selected || n.mutating || tags.batch.model.Enabled(),
			Run: func() { n.addHistoryEntry(tags.Selected) }},
	}, func() {
		more := kit.TagToolbarButton(c, uikit.HeaderAction{Icon: "more", Label: n.text("tag_actions", "Tag actions"),
			Disabled: !selected || tags.batch.model.Enabled() || n.mutating})
		if more.Clicked() {
			n.menu.Open(more, func() []uikit.MenuAction {
				sort, sortLabel := "count", n.text("sort_usage")
				if tags.Sort == "count" {
					sort, sortLabel = "time", n.text("sort_time")
				}
				edit := !tagedit.IsReserved(tags.Selected)
				return []uikit.MenuAction{
					{Label: sortLabel, Run: func() { tags.Sort = sort; n.editQuery(false) }},
					{Label: n.text("tag_rename"), Disabled: !edit, Run: func() { n.startTagDialog(tags, tagedit.Rename) }},
					{Label: n.text("tag_remove"), Disabled: !edit, Run: func() { n.startTagDialog(tags, tagedit.Remove) }},
				}
			})
		}
	})
	if catalog.Failed() {
		if kit.Button(c, uikit.ButtonOptions{Label: n.text("common_retry", "Retry loading tags")}).Clicked() {
			n.loadTagCatalog()
		}
	} else if !selected {
		label := n.text("tag_library_empty", "No tags")
		if catalog.Loading() {
			label = n.text("common_loading", "Loading tags…")
		} else if catalog.Snapshot().Len() > 0 {
			label = n.text("tag_select_hint", "Select a tag to see its items")
		}
		ui.Text(c, label).TextColor(c.Theme().TextMuted).Padding(8)
	}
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
	tags.entryDelete = &nativeTagEntryDeletion{ref: ref, open: true}
}

func (n *nativeMain) tagEntryDeleteDialog(c *ui.Context, kit uikit.Kit, tags *nativeTagLibrary) {
	dialog := tags.entryDelete
	kit.Confirmation(c, &dialog.open, uikit.ConfirmationOptions{
		DialogViewOptions: uikit.DialogViewOptions{Title: n.text("confirm_delete"), CloseLabel: n.text("common_close"), Busy: n.mutating},
		Message:           n.text("confirm_delete_desc"), CancelLabel: n.text("common_cancel"), ConfirmLabel: n.text("common_delete"),
		Confirm: func() { n.confirmTagEntryDelete(tags, dialog) },
	})
	if !dialog.open {
		tags.entryDelete = nil
	}
}

func (n *nativeMain) confirmTagEntryDelete(tags *nativeTagLibrary, dialog *nativeTagEntryDeletion) {
	if n.tagLibrary != tags || tags.entryDelete != dialog || !dialog.open || n.mutating {
		return
	}
	dialog.open = false
	if !n.history.IsCurrent(dialog.ref) {
		n.notice = n.text("tag_selection_changed")
		return
	}
	n.startRowAction(dialog.ref, history.Delete, false, true)
}

func (n *nativeMain) startTagDialog(tags *nativeTagLibrary, action tagedit.Action) {
	if n.tagLibrary != tags || !n.canOpenHistoryDialog() {
		return
	}
	if form := tagedit.NewCatalogForm(n.history.State(), action, tags.Selected); form != nil {
		n.resetPreviewSelection()
		tags.dialog = &nativeTagDialog{form: form, open: true, focus: true}
	}
}

func (n *nativeMain) tagLibraryDialog(c *ui.Context, kit uikit.Kit, tags *nativeTagLibrary) {
	dialog := tags.dialog
	form := dialog.form
	if !form.BoundTo(n.history.State(), tags.Selected) {
		tags.dialog = nil
		return
	}
	title, confirm := n.text("tag_create"), n.text("native_create")
	switch form.Action() {
	case tagedit.Rename:
		title, confirm = n.text("tag_rename"), n.text("common_save")
	case tagedit.Remove:
		title, confirm = n.text("tag_remove"), n.text("tag_remove", "Remove")
	}
	kit.DialogView(c, &dialog.open, uikit.DialogViewOptions{Title: title, CloseLabel: n.text("common_close"), Busy: n.mutating}, func() {
		switch form.Action() {
		case tagedit.Remove:
			message := n.text("native_remove_tag_message")
			ui.Text(c, strings.ReplaceAll(message, "{tag}", form.Original())).Wrap()
		default:
			input := kit.TagNameField(c, &form.Value, n.text("tag_name"), n.mutating)
			if dialog.focus {
				controls.RequestDialogFocus(c, input)
			}
		}
		dialog.focus = false
		if message := n.tagEditMessage(form.Feedback()); message != "" {
			ui.Text(c, message).TextColor(c.Theme().Danger).Wrap()
		}
		ui.Row(c).Justify(ui.End).Children(func() {
			disabled := n.mutating || !form.CanSubmit()
			if n.mainKit().Button(c, uikit.ButtonOptions{Label: confirm, Disabled: disabled}).Clicked() {
				n.commitTagDialog(tags, dialog)
			}
		})
	}, nil)
	if !dialog.open {
		tags.dialog = nil
	}
}

func (n *nativeMain) commitTagDialog(tags *nativeTagLibrary, dialog *nativeTagDialog) {
	if n.session == nil || n.mutating || n.tagLibrary != tags || tags.dialog != dialog || !dialog.open {
		return
	}
	form := dialog.form
	if !form.BoundTo(n.history.State(), tags.Selected) {
		tags.dialog = nil
		return
	}
	change, existing := form.Begin(n.history.State(), tags.Selected, slices.Collect(n.tagCatalog.Snapshot().Names()))
	if existing != "" {
		tags.Selected, tags.nameQuery, tags.dialog = existing, "", nil
		n.editQuery(false)
	}
	if change == nil {
		return
	}
	session, library := n.session, n.library
	n.mutating = true
	go func() {
		ctx, cancel := context.WithTimeout(session, 5*time.Second)
		defer cancel()
		err := library.EditTag(ctx, string(change.Action), change.Name, change.NewName, change.Scope)
		n.update(session, func() {
			n.mutating = false
			if n.tagLibrary != tags || tags.dialog != dialog || !dialog.open ||
				!form.Finish(change, n.history.State(), tags.Selected, err) {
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
			tags.dialog = nil
			n.editQuery(false)
			n.tagCatalog.Invalidate()
			n.loadTagCatalog()
		})
	}()
}
