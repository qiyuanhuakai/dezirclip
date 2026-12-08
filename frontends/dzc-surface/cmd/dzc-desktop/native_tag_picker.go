package main

import (
	"slices"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/taglibrary"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/controls"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/uikit"
)

type nativeTagSuggestionView struct {
	open                  *ui.Signal[bool]
	names                 *ui.Signal[[]string]
	active, status, retry *ui.Signal[string]
	colors                *ui.Signal[uint64]
}

type nativeTagSuggestions struct {
	view                                   *nativeTagSuggestionView
	requested, visible, focused, composing bool
	query, matchesQuery                    string
	revision                               uint64
	matches                                []string
	list                                   *ui.ListElement[string, string]
}

func (picker *nativeTagSuggestions) presentation() *nativeTagSuggestionView {
	if picker.view == nil {
		picker.view = &nativeTagSuggestionView{
			open: ui.NewSignal(false), names: ui.NewSignalFunc([]string(nil), slices.Equal),
			active: ui.NewSignal(""), status: ui.NewSignal(""), retry: ui.NewSignal(""),
			colors: ui.NewSignal(uint64(0)),
		}
	}
	return picker.view
}

func (picker *nativeTagSuggestions) dismiss() {
	picker.requested = false
	picker.setVisible(false)
	if picker.view != nil {
		picker.view.active.Set("")
	}
}

func (picker *nativeTagSuggestions) setVisible(visible bool) {
	picker.visible = visible
	if visible {
		picker.presentation().open.Set(true)
	} else if picker.view != nil {
		picker.view.open.Set(visible)
	}
}

func (picker *nativeTagSuggestions) retire() {
	picker.dismiss()
	picker.focused, picker.composing = false, false
	picker.query, picker.matchesQuery, picker.revision = "", "", 0
	picker.matches = nil
	if picker.view != nil {
		picker.view.names.Set(nil)
		picker.view.status.Set("")
		picker.view.retry.Set("")
		picker.view.colors.Notify()
	}
}

func (picker *nativeTagSuggestions) refresh(query string, catalog *taglibrary.Catalog) {
	picker.query = query
	if picker.matchesQuery == query && picker.revision == catalog.Revision() {
		return
	}
	view := picker.presentation()
	changed := picker.matchesQuery != query
	picker.matchesQuery, picker.revision = query, catalog.Revision()
	needle := strings.TrimSpace(query)
	if tag, ok := taglibrary.ParseTagQuery(query); ok {
		needle = tag
	}
	needle = strings.ToLower(needle)
	var matches []string
	for name := range catalog.Snapshot().Names() {
		if strings.Contains(strings.ToLower(name), needle) {
			matches = append(matches, name)
		}
	}
	picker.matches = matches
	if changed || !slices.Contains(matches, view.active.Peek()) {
		view.active.Set("")
	}
	view.names.Set(matches)
	if changed && picker.list != nil {
		picker.list.ScrollTo(0, style.Start)
	}
}

func (picker *nativeTagSuggestions) move(key ui.Key) bool {
	last := len(picker.matches) - 1
	if last < 0 {
		return false
	}
	active := picker.presentation().active
	index := slices.Index(picker.matches, active.Peek())
	switch key {
	case ui.KeyDown:
		index = min(index+1, last)
	case ui.KeyUp:
		if index < 0 {
			index = last
		} else {
			index = max(0, index-1)
		}
	case ui.KeyHome:
		if index < 0 {
			return false
		}
		index = 0
	case ui.KeyEnd:
		if index < 0 {
			return false
		}
		index = last
	default:
		return false
	}
	active.Set(picker.matches[index])
	if picker.list != nil {
		picker.list.ScrollTo(index, style.Center)
	}
	return true
}

type tagSuggestionRenderer func(*ui.Context, ui.Element, *ui.Signal[bool], controls.SearchSuggestionsOptions)

func compatibilityTagSuggestions(kit uikit.Kit) tagSuggestionRenderer {
	return func(c *ui.Context, input ui.Element, open *ui.Signal[bool], options controls.SearchSuggestionsOptions) {
		kit.TagSuggestions(c, input, open, uikit.TagSuggestionsOptions(options))
	}
}

func (picker *nativeTagSuggestions) mount(c *ui.Context, input ui.Element, options controls.SearchSuggestionsOptions, render tagSuggestionRenderer) {
	view := picker.presentation()
	options.Names, options.Active = view.names.Get, view.active
	options.Status, options.Retry = view.status.Get, view.retry.Get
	options.OnList = func(list *ui.ListElement[string, string]) { picker.list = list }
	if color := options.Color; color != nil {
		options.Color = func(name string) style.Color {
			view.colors.Get()
			return color(name)
		}
	}
	ui.Watch(view.open.Get, func(open, _ bool) {
		if !open && picker.visible {
			picker.dismiss()
		}
	})
	options.OnPanel = func(panel ui.Element) {
		hovered := ui.NewSignal(false)
		panel.OnHover(hovered.Set)
		ui.Watch(func() bool { return input.Focused() || panel.FocusWithin() || hovered.Get() }, func(engaged, _ bool) {
			if !engaged {
				picker.dismiss()
			}
		})
	}
	render(c, input, view.open, options)
	ui.OnCleanup(func() {
		picker.list = nil
		picker.focused = false
		picker.dismiss()
	})
}

func (picker *nativeTagSuggestions) key(key ui.TextKey, catalog *taglibrary.Catalog, choose func(string) string) bool {
	if !picker.visible || !picker.presentation().open.Peek() || picker.composing {
		return false
	}
	if key.Key == ui.KeyEscape {
		picker.dismiss()
		return true
	}
	picker.refresh(key.Text(), catalog)
	if key.Key == ui.KeyEnter {
		active := picker.presentation().active.Peek()
		if slices.Contains(picker.matches, active) {
			key.SetText(choose(active))
			return true
		}
		// Do not paste a clipboard entry while the user is choosing a tag.
		return len(picker.matches) != 0
	}
	return picker.move(key.Key)
}
