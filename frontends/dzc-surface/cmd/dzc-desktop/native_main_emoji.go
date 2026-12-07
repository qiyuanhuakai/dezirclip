package main

import (
	"bytes"
	"context"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/charactersend"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/emojifavorites"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/preview"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/internal/desktop/platform"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/controls"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/uikit"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-presets"
)

type nativeEmojiPanel struct {
	favoriteModel  emojifavorites.Controller
	favorites      ui.ListState
	thumbnails     preview.Cache[string, ui.ImageSource]
	query, nextTab string
	visibleTab     string
	searching      bool
	results        map[string]*nativeCharacterResults
	tabTheme       nativeCharacterTabTheme
}

type nativeCharacterTabTheme struct {
	id          string
	light, dark controls.Kit
	available   bool
}

type nativeCharacterResults struct {
	query    string
	matches  []characterGroup
	groups   []uikit.CharacterGroup
	language nativeLanguage
	list     ui.ListState
}

func (n *nativeMain) openEmoji() {
	n.resetPreviewSelection()
	panel := n.emojiPanel()
	panel.query, panel.visibleTab = "", ""
	n.showEmoji = true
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

var nativeEmojiTabEnter = ui.ElementTransition{
	Duration: nativeAppearanceMotion,
	Position: true,
	Enter:    &ui.Motion{Y: 5, Opacity: 0.75},
}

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
		}
	})
}

func (n *nativeMain) emojiTabStrip(c *ui.Context, panel *nativeEmojiPanel, legacy uikit.Kit, selected string, onSelect func(string)) ui.Element {
	label := n.text("emoji_panel")
	disabled := n.preferenceUnavailable("")
	tabs := []controls.TabOption{
		{ID: "emoji", Label: n.text("emoji_tab"), Disabled: disabled},
		{ID: "symbols", Label: n.text("emoji_symbols_tab"), Disabled: disabled},
		{ID: "favorites", Label: n.text("emoji_favorites"), Disabled: disabled},
	}
	if n.importedTheme == nil {
		theme := n.themeBase()
		if panel.tabTheme.id != theme {
			panel.tabTheme = loadNativeCharacterTabTheme(theme)
		}
		if panel.tabTheme.available {
			kit := panel.tabTheme.light
			if n.mode == "dark" {
				kit = panel.tabTheme.dark
			}
			kit = kit.WithInterfaceFont(nativeInterfaceFont(n.preferences)).WithSurfaceOpacity(n.currentSurfaceOpacity())
			_, trigger := kit.TabStrip(c, controls.TabsOptions{
				Label: label, Value: selected, Tabs: tabs, OnChange: onSelect,
			}, true)
			return trigger
		}
	}
	legacyTabs := make([]uikit.CharacterTab, len(tabs))
	for i, tab := range tabs {
		legacyTabs[i] = uikit.CharacterTab{ID: tab.ID, Label: tab.Label}
	}
	return legacy.CharacterTabStrip(c, label, legacyTabs, selected, disabled, onSelect)
}

func loadNativeCharacterTabTheme(id string) nativeCharacterTabTheme {
	result := nativeCharacterTabTheme{id: id}
	data, err := presets.ReadRecipe(id)
	if err != nil {
		return result
	}
	theme, err := controls.ReadCompiledTheme(bytes.NewReader(data))
	if err != nil {
		return result
	}
	light, lightErr := theme.Kit("light")
	dark, darkErr := theme.Kit("dark")
	result.light, result.dark, result.available = light, dark, lightErr == nil && darkErr == nil
	return result
}

func (n *nativeMain) emojiView(c *ui.Context) {
	kit := n.mainKit()
	width, _ := c.Size()
	kit.CharacterPanel(c.Key("character-panel"), width, func(contentWidth float32) {
		panel := n.emojiPanel()
		if panel.favoriteModel.Sync(n.emojiFavoriteScope()) {
			panel.thumbnails.Invalidate(nil)
		}
		selected := n.emojiTab()
		trigger := n.emojiTabStrip(c.Key("character-tabs"), panel, kit, selected, func(selection string) {
			if selection != selected {
				panel.nextTab = selection
				n.saveEmojiTab(panel)
			}
		})
		tab := selected
		if tab == "favorites" {
			n.ensureEmojiFavorites(panel)
		}
		query := strings.TrimSpace(panel.query)
		results := panel.results[tab]
		showSearch := tab != "favorites"
		if tab == "favorites" {
			showSearch = panel.favoriteModel.Loading() && panel.visibleTab != "" && panel.visibleTab != "favorites"
		} else if panel.visibleTab == "favorites" {
			// Keep the favorites layout until the character list and its search field can enter together.
			if results == nil || results.query != query {
				n.refreshEmojiResults(panel, tab, query)
				results = panel.results[tab]
			}
			showSearch = results != nil && results.query == query
		}
		var composing bool
		if showSearch {
			ui.Column(c.Key("character-search")).FillWidth().Transition(nativeSettingReveal).Children(func() {
				kit.CharacterSearch(c.Key("character-query"), &panel.query, n.text("emoji_search"), func(editingComposition bool) {
					composing = editingComposition
				})
			})
			query = strings.TrimSpace(panel.query)
		}
		if tab != "favorites" && showSearch && !composing && (results == nil || results.query != query) {
			n.refreshEmojiResults(panel, tab, query)
			results = panel.results[tab]
		}
		// Keep the current results mounted until the replacement exists. The
		// tab strip and search input have independent, stable identity.
		visible := tab
		if panel.visibleTab != "" && panel.visibleTab != tab {
			waiting := tab == "favorites" && panel.favoriteModel.Loading() ||
				tab != "favorites" && (results == nil || !composing && results.query != query)
			if waiting {
				visible = panel.visibleTab
				results = panel.results[visible]
			}
		}
		panel.visibleTab = visible
		content := ui.Column(c.Key("character-tab-content")).Role(ui.RoleTabPanel).LabelledBy(trigger).
			Busy(visible != tab).FillWidth().Grow(1).Shrink(1).MinHeight(0).Clip()
		trigger.Controls(content)
		content.Children(func() {
			ui.Column(c.Key(visible)).Fill().Shrink(1).MinHeight(0).Transition(nativeEmojiTabEnter).Children(func() {
				switch {
				case visible == "favorites":
					n.emojiFavoritesView(c, contentWidth, visible != tab)
				case results == nil:
					kit.SettingsLabel(c, n.text("common_loading", "Loading…")).AlignSelf(ui.Center)
				default:
					pending := visible != tab || !composing && results.query != query
					n.drawEmojiResults(c, kit, visible, contentWidth, results, pending)
				}
			})
		})
	})
}

func (n *nativeMain) drawEmojiResults(c *ui.Context, kit uikit.Kit, tab string, contentWidth float32, results *nativeCharacterResults, pending bool) {
	if language := n.language(); results.language != language || results.groups == nil {
		results.language = language
		results.groups = make([]uikit.CharacterGroup, 0, len(results.matches))
		for _, group := range results.matches {
			results.groups = append(results.groups, uikit.CharacterGroup{Label: n.emojiGroupName(group.ID), Choices: group.choices})
		}
	}
	label := n.text("emoji_tab")
	if tab == "symbols" {
		label = n.text("emoji_symbols_tab")
	}
	kit.CharacterList(c.Key("character-results"), &results.list, contentWidth, results.groups, label,
		n.text("emoji_search_empty"), n.mutating || pending, func(value string) { n.sendEmoji("text", value) })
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
			// If the query or tab changed while the worker was busy,
			// the next frame can start the latest request.
			return n.showEmoji && n.emojiTab() != "favorites"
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
	n.mutating, n.notice = true, ""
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
			if !current {
				return
			}
			switch result.Outcome {
			case charactersend.Failed:
				n.notice = n.text("native_emoji_send_failed")
			case charactersend.Copied:
				n.notice = n.text("screenshot_captured")
			}
		})
	}()
}

func (n *nativeMain) characterSendScope() charactersend.Scope {
	state := n.history.State()
	return charactersend.Scope{ServiceInstanceId: state.ServiceInstanceId, ExpectedEpoch: state.PrivacyEpoch}
}
