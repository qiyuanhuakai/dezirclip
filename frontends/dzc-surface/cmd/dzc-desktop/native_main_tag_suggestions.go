package main

import (
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/taglibrary"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/uikit"
)

type clipboardSearchBindings struct {
	query, filter  *ui.Signal[string]
	focus, visible *ui.Signal[bool]
}

func (n *nativeMain) clipboardSearch() *clipboardSearchBindings {
	if n.searchBindings == nil {
		n.searchBindings = &clipboardSearchBindings{
			query: ui.NewSignal(n.query), filter: ui.NewSignal(n.kind),
			focus: ui.NewSignal(false), visible: ui.NewSignal(false),
		}
	}
	return n.searchBindings
}

func (n *nativeMain) syncClipboardSearch() {
	if n.searchBindings == nil {
		return
	}
	visible := n.historyHeaderVisible() &&
		(n.preferences["app.show_search_box"] != "false" || n.temporarySearch || n.query != "")
	if !visible {
		n.tagSuggestions.dismiss()
	}
	n.searchBindings.visible.Set(visible)
}

func (n *nativeMain) requestSearchFocus() {
	if tags := n.tagLibrary; tags != nil {
		if tags.view != nil {
			tags.view.focus.Set(true)
		} else {
			n.focusSearch = true
		}
		return
	}
	n.temporarySearch = true
	bindings := n.clipboardSearch()
	n.syncClipboardSearch()
	bindings.focus.Set(true)
}

func (n *nativeMain) setClipboardQuery(value string) {
	n.query = value
	n.clipboardSearch().query.Set(value)
	n.syncClipboardSearch()
}

func (n *nativeMain) bindClipboardSearch(c *ui.Context, kit uikit.Kit, header *uikit.HeaderOptions) {
	bindings := n.clipboardSearch()
	if n.focusSearch {
		n.focusSearch = false
		n.requestSearchFocus()
	}
	n.syncClipboardSearch()
	header.Query, header.Filter, header.FocusQuery = bindings.query, bindings.filter, bindings.focus
	header.ShowSearch = bindings.visible.Get
	header.Placeholder = n.text("search_placeholder", "Search clipboard…")
	header.OnQueryEdit = n.clipboardQueryEdited
	header.OnQueryKey = n.searchKey
	header.QueryFocus = n.clipboardQueryFocus
	header.QueryPopup = func(input ui.Element) { n.tagSuggestionsView(c, kit, input) }
	ui.Watch(bindings.filter.Get, func(kind, _ string) {
		if n.kind != kind {
			n.kind = kind
			n.editQuery(n.tagSuggestions.composing)
		}
	})
}

func (n *nativeMain) clipboardQueryEdited(composing bool) {
	picker := &n.tagSuggestions
	picker.composing = composing
	query := n.clipboardSearch().query.Peek()
	if picker.focused && !composing && picker.query != query {
		picker.requested = true
	}
	n.query = query
	n.syncClipboardSearch()
	if n.historyHeaderVisible() {
		n.editQuery(composing)
	}
	n.refreshTagSuggestions()
}

func (n *nativeMain) clipboardQueryFocus(focused bool) {
	picker := &n.tagSuggestions
	wasFocused := picker.focused
	picker.focused = focused
	if focused && !wasFocused && !picker.composing {
		picker.requested = true
	}
	n.refreshTagSuggestions()
}

func (n *nativeMain) loadTagCatalog() {
	if n.library == nil {
		return
	}
	session := n.session
	ctx, read := n.tagCatalog.Begin(session, n.history.State())
	if read == nil {
		return
	}
	reader := n.library.reader()
	go func() {
		counts, err := reader.TagCounts(ctx, read.Scope())
		snapshot := taglibrary.NewSnapshot(counts)
		n.updateIfChanged(session, func() bool {
			if !n.tagCatalog.Complete(read, n.history.State(), snapshot, err) {
				return false
			}
			if n.selectInitialTag() {
				n.editQuery(false)
			}
			n.refreshTagSuggestions()
			return n.tagLibrary != nil
		})
	}()
}

func (n *nativeMain) canShowTagSuggestions() bool {
	return n.historyHeaderVisible() && n.session != nil &&
		n.history.State().ServiceInstanceId != "" && !n.history.Failed() && !n.hasHistoryDialog()
}

func (n *nativeMain) refreshTagSuggestions() {
	picker, catalog := &n.tagSuggestions, &n.tagCatalog
	if !n.canShowTagSuggestions() {
		picker.dismiss()
		return
	}
	if picker.requested && !catalog.Fresh() && !catalog.Failed() {
		n.loadTagCatalog()
	}
	if !picker.composing {
		picker.refresh(n.query, catalog)
	}
	if !picker.requested {
		return
	}
	view := picker.presentation()
	status, retry := "", ""
	if catalog.Failed() {
		retry = n.text("tag_load_failed") + " · " + n.text("common_retry")
	}
	if len(picker.matches) == 0 {
		status = n.text("tag_no_matching_tags")
		if catalog.Loading() {
			status = n.text("common_loading")
		}
	} else if n.library != nil && n.cardTagColors == nil && !n.readingTagColors {
		n.loadCardTagColors()
	}
	view.status.Set(status)
	view.retry.Set(retry)
	_, explicitTag := taglibrary.ParseTagQuery(picker.query)
	// Plain search uses the clipboard list's arrow keys when no tags match.
	picker.setVisible(len(picker.matches) != 0 || explicitTag || strings.TrimSpace(picker.query) == "" || catalog.Failed())
}

func (n *nativeMain) tagSuggestionsView(c *ui.Context, kit uikit.Kit, input ui.Element) {
	picker := &n.tagSuggestions
	picker.mount(c, kit, input, uikit.TagSuggestionsOptions{
		Label: n.text("tags"), Color: n.cardTagColor,
		OnSelect: func(name string) {
			if n.canShowTagSuggestions() && slices.Contains(picker.matches, name) {
				n.selectSuggestedTag(name)
			}
		},
		OnRetry: func() {
			n.loadTagCatalog()
			n.refreshTagSuggestions()
			n.requestSearchFocus()
		},
	})
}

func (n *nativeMain) selectSuggestedTag(name string) string {
	picker := &n.tagSuggestions
	query := "tag:" + name
	picker.query, picker.focused = query, true
	picker.dismiss()
	n.setClipboardQuery(query)
	n.requestSearchFocus()
	return query
}

func (n *nativeMain) tagSuggestionKey(key ui.TextKey) bool {
	return n.canShowTagSuggestions() && n.tagSuggestions.key(key, &n.tagCatalog, n.selectSuggestedTag)
}

func (n *nativeMain) tagSuggestionColorsChanged() {
	if picker := n.tagSuggestions.view; picker != nil {
		picker.colors.Notify()
	}
}
