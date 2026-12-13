package main

import (
	"context"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/charactersend"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/emojifavorites"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/preview"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/internal/desktop/platform"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/patterns"
	nativerecipes "github.com/qiyuanhuakai/deziro-ui/packages/ui-presets/recipes/native"
)

type nativeEmojiPanel struct {
	favoriteModel  emojifavorites.Controller
	favorites      nativeCharacterViewport
	characters     map[string]*nativeCharacterViewport
	display        *characterDisplay
	current        *ui.Signal[*nativeCharacterResults]
	thumbnails     preview.Cache[string, ui.ImageSource]
	query, nextTab string
	visibleTab     string
	searching      bool
	composing      bool
	results        map[string]*nativeCharacterResults
}

type nativeCharacterResults struct {
	query    string
	matches  []characterGroup
	groups   []patterns.CharacterGroup
	language nativeLanguage
}

type nativeCharacterViewport struct {
	list   patterns.VirtualListState
	scroll *ui.ScrollState
}

func (viewport *nativeCharacterViewport) trackScroll() {
	if viewport.scroll == nil {
		viewport.scroll = ui.NewScrollState()
	}
	if viewport.list.List != nil {
		viewport.list.List.TrackScroll(viewport.scroll)
	}
}

func (viewport *nativeCharacterViewport) reset() {
	viewport.list.Reset()
	if viewport.scroll != nil {
		viewport.scroll.ScrollTo(0, 0)
	}
}

func (n *nativeMain) openEmoji() {
	n.resetPreviewSelection()
	panel := n.emojiPanel()
	panel.query, panel.visibleTab = "", ""
	panel.composing = false
	if panel.display != nil {
		panel.display.query.Set("")
	}
	n.showEmoji = true
	n.refreshEmojiPanel()
}

func (n *nativeMain) closeEmoji() {
	if !n.mutating {
		n.showEmoji = false
		if n.history.Deferred() {
			n.loadPage()
		}
	}
}

const nativeEmojiTabSetting = "app.emoji_panel_tab"

func (n *nativeMain) emojiTab() string {
	if n.emoji != nil && n.emoji.nextTab != "" {
		return n.emoji.nextTab
	}
	switch tab := n.displayedSetting(nativeEmojiTabSetting, "emoji"); tab {
	case "favorites", "symbols":
		return tab
	default:
		return "emoji"
	}
}

func (n *nativeMain) saveEmojiTab(panel *nativeEmojiPanel) {
	if panel.nextTab == "" || n.preferenceUnavailable(nativeEmojiTabSetting) {
		return
	}
	tab := panel.nextTab
	panel.nextTab = ""
	if tab == n.emojiTab() {
		return
	}
	n.savePreference(nativeEmojiTabSetting, tab, 4*time.Second, func(ctx context.Context, epoch uint64) error {
		return n.library.SetSetting(ctx, nativeEmojiTabSetting, tab, epoch)
	}, func(error) {
		if n.emoji == panel {
			n.saveEmojiTab(panel)
			n.refreshEmojiPanel()
		}
	})
}

func (n *nativeMain) mainCharacters() *patterns.Characters {
	if n.importedTheme != nil {
		return n.customStyles().Characters()
	}
	return patterns.NewCharacters(nativerecipes.Characters(n.themeBase(), n.mode), nativeInterfaceFont(n.preferences), n.controlSurfaceOpacity)
}

func (n *nativeMain) emojiView(c *ui.Context, kit *patterns.Characters, toolbar *patterns.Toolbar) {
	panel := n.emojiPanel()
	n.refreshEmojiPanel()
	display := panel.display
	display.draw(c, kit, toolbar, characterViewOptions{
		label: n.text("emoji_panel"), searchLabel: n.text("emoji_search"), motion: nativeAppearanceMotion,
		tabs: []patterns.CharacterTab{
			{ID: "emoji", Label: n.text("emoji_tab")},
			{ID: "symbols", Label: n.text("emoji_symbols_tab")},
			{ID: "favorites", Label: n.text("emoji_favorites")},
		},
		onSelect: func(tab string) {
			if tab == n.emojiTab() || n.preferenceUnavailable("") {
				return
			}
			panel.nextTab = tab
			n.saveEmojiTab(panel)
			n.refreshEmojiPanel()
		},
		onEdit: func(composing bool) {
			panel.query, panel.composing = display.query.Peek(), composing
			n.refreshEmojiPanel()
		},
		page: func(tab string, width func() float32) {
			if tab == "favorites" {
				n.emojiFavoritesView(c, kit, panel, width)
			} else {
				n.drawEmojiResults(c, kit, panel, tab, width)
			}
		},
	})
}

func (n *nativeMain) refreshEmojiPanel() {
	panel := n.emoji
	if panel == nil || !n.showEmoji {
		return
	}
	tab := n.emojiTab()
	panel.ensureDisplay(tab)
	if panel.favoriteModel.Sync(n.emojiFavoriteScope()) {
		panel.thumbnails.Invalidate(nil)
		panel.display.favorites.Notify()
		panel.display.previews.Notify()
	}
	query := strings.TrimSpace(panel.query)
	if tab == "favorites" {
		n.ensureEmojiFavorites(panel)
	} else if results := panel.results[tab]; !panel.composing && (results == nil || results.query != query) {
		n.refreshEmojiResults(panel, tab, query)
	}
	visible := tab
	if panel.visibleTab != "" && tab != panel.visibleTab {
		results := panel.results[tab]
		waiting := tab == "favorites" && panel.favoriteModel.Loading() ||
			tab != "favorites" && (results == nil || !panel.composing && results.query != query)
		if waiting {
			visible = panel.visibleTab
		}
	}
	results := panel.results[visible]
	pending := visible != tab || tab != "favorites" && (results == nil || !panel.composing && results.query != query)
	panel.visibleTab = visible
	panel.display.selected.Set(tab)
	panel.current.Set(results)
	panel.display.visible.Set(visible)
	panel.display.status.Set(characterDisplayState{
		pending: pending, disabled: n.preferenceUnavailable(""), readOnly: n.private,
	})
}

func (panel *nativeEmojiPanel) ensureDisplay(tab string) {
	if panel.display == nil {
		panel.display = newCharacterDisplay(panel.query, tab, panel.visibleTab)
		panel.current = ui.NewSignal[*nativeCharacterResults](nil)
	}
}

func (n *nativeMain) drawEmojiResults(c *ui.Context, kit *patterns.Characters, panel *nativeEmojiPanel, tab string, width func() float32) {
	if panel.characters == nil {
		panel.characters = make(map[string]*nativeCharacterViewport, 2)
	}
	viewport := panel.characters[tab]
	if viewport == nil {
		viewport = &nativeCharacterViewport{}
		panel.characters[tab] = viewport
	}
	groups := func() []patterns.CharacterGroup {
		results := panel.current.Get()
		if results == nil {
			return nil
		}
		if language := n.language(); results.language != language || results.groups == nil {
			results.language = language
			results.groups = make([]patterns.CharacterGroup, 0, len(results.matches))
			for _, group := range results.matches {
				results.groups = append(results.groups, patterns.CharacterGroup{Label: n.emojiGroupName(group.ID), Choices: group.choices})
			}
		}
		return results.groups
	}
	ui.Show(func() bool { return panel.current.Get() != nil }, func() {
		label := n.text("emoji_tab")
		if tab == "symbols" {
			label = n.text("emoji_symbols_tab")
		}
		kit.CharacterList(c, &viewport.list, width, groups, label,
			n.text("emoji_search_empty"), func() bool {
				status := panel.display.status.Get()
				return status.disabled || status.pending
			}, func(value string) { n.sendEmoji("text", value) })
		viewport.trackScroll()
	}, func() {
		ui.Text(n.text("common_loading", "Loading…")).Style(style.AlignSelf(style.Center))
	})
}

func (n *nativeMain) retireEmojiPanel(keepView bool) {
	panel := n.emoji
	if panel == nil {
		return
	}
	panel.thumbnails.Invalidate(nil)
	panel.thumbnails = preview.Cache[string, ui.ImageSource]{}
	panel.favoriteModel = emojifavorites.Controller{}
	panel.favorites.reset()
	panel.searching, panel.composing, panel.nextTab = false, false, ""
	if panel.display != nil {
		panel.display.favorites.Notify()
		panel.display.previews.Notify()
	}
	if !keepView {
		n.emoji = nil
	}
}

var (
	browseEmoji   = sync.OnceValue(func() []characterGroup { return characterChoices("emoji", "") })
	browseSymbols = sync.OnceValue(func() []characterGroup { return characterChoices("symbols", "") })
)

func characterChoices(tab, query string) []characterGroup {
	groups := slices.Clone(searchCharacters(tab, query))
	searching := strings.TrimSpace(query) != ""
	for i := range groups {
		groups[i].choices = previewCharacterChoices(groups[i].choices, tab, searching)
	}
	return groups
}

func (n *nativeMain) refreshEmojiResults(panel *nativeEmojiPanel, tab, query string) {
	if panel.searching {
		return
	}
	find := func() []characterGroup {
		if query == "" {
			if tab == "symbols" {
				return browseSymbols()
			}
			return browseEmoji()
		}
		return characterChoices(tab, query)
	}
	apply := func(matches []characterGroup) {
		if panel.results == nil {
			panel.results = make(map[string]*nativeCharacterResults, 2)
		}
		panel.results[tab] = &nativeCharacterResults{query: query, matches: matches}
		if viewport := panel.characters[tab]; viewport != nil {
			viewport.reset()
		}
	}
	session := n.session
	if session == nil {
		apply(find())
		return
	}
	panel.searching = true
	go func() {
		matches := find()
		n.updateIfChanged(session, func() bool {
			panel.searching = false
			if n.emoji != panel {
				return false
			}
			if strings.TrimSpace(panel.query) == query {
				apply(matches)
			}
			n.refreshEmojiPanel()
			return false
		})
	}()
}

func (n *nativeMain) emojiGroupName(name string) string {
	switch name {
	case "expressions":
		return n.text("emoji_group_expressions")
	case "people":
		return n.text("emoji_group_people")
	case "animals":
		return n.text("emoji_group_animals")
	case "food":
		return n.text("emoji_group_food")
	case "activities":
		return n.text("emoji_group_activities")
	case "travel":
		return n.text("emoji_group_travel")
	case "objects":
		return n.text("emoji_group_objects")
	case "emojiSymbols":
		return n.text("emoji_group_emojisymbols")
	case "flags":
		return n.text("emoji_group_flags")
	case "arrows":
		return n.text("emoji_group_arrows")
	case "math":
		return n.text("emoji_group_math")
	case "boxDrawing":
		return n.text("emoji_group_boxdrawing")
	case "currency":
		return n.text("emoji_group_currency")
	case "otherSymbols":
		return n.text("emoji_group_othersymbols")
	case "punctuation":
		return n.text("emoji_group_punctuation")
	default:
		return name
	}
}

func (n *nativeMain) sendEmoji(kind, value string) {
	if n.session == nil || n.mutating {
		return
	}
	scope := n.characterSendScope()
	request := n.characterSend.Begin(scope, kind, value, platform.NativeWayland())
	if request == nil {
		return
	}
	if runtime.GOOS == "darwin" {
		n.capturePassiveTarget()
	}
	n.mutating, n.notice = true, ""
	n.refreshEmojiPanel()
	session, actions := n.session, n.actions
	actions.diagnostics.record("emoji-send-requested", 0, nil)
	go func() {
		ctx, cancel := context.WithTimeout(session, 5*time.Second)
		defer cancel()
		result := request.Apply(ctx, charactersend.Effects{
			CanAutoPaste: n.canAutoPaste,
			Send:         actions.sendEmojiOwned,
			ForegroundCopy: func(ctx context.Context, previous error, params protocol.WindowEmojiParams) error {
				return n.copyForegroundFallback(ctx, previous, protocol.MethodDesktopWindowEmojiOffer, params,
					params.ServiceInstanceId, params.ExpectedEpoch)
			},
		})
		if result.TargetMissing {
			actions.diagnostics.record("emoji-paste-target-unavailable", 0, nil)
		}
		stage := "emoji-send-failed"
		switch result.Outcome {
		case charactersend.Pasted:
			stage = "emoji-paste-completed"
		case charactersend.Copied:
			stage = "emoji-copy-completed"
		}
		actions.diagnostics.record(stage, 0, result.Err)
		n.update(session, func() {
			finished, current := n.characterSend.Finish(request, n.characterSendScope())
			if !finished {
				return
			}
			n.mutating = false
			n.refreshEmojiPanel()
			if !current {
				return
			}
			switch result.Outcome {
			case charactersend.Failed:
				n.notice = n.text("native_emoji_send_failed")
			case charactersend.Copied:
				n.notice = n.text("screenshot_captured")
				if runtime.GOOS == "darwin" {
					n.notice = n.text("mac_manual_paste")
				}
			}
		})
	}()
}

func (n *nativeMain) characterSendScope() charactersend.Scope {
	state := n.history.State()
	return charactersend.Scope{ServiceInstanceId: state.ServiceInstanceId, ExpectedEpoch: state.PrivacyEpoch}
}
