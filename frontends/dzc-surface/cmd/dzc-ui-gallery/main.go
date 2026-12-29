package main

import (
	"github.com/MoeForge/moego/json"
	"flag"
	"fmt"
	"github.com/MoeForge/moego/png"
	"log"
	"os"
	"strings"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/controls"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/patterns"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/theme"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-presets"
	nativerecipes "github.com/qiyuanhuakai/deziro-ui/packages/ui-presets/recipes/native"
)

const longApplicationLabel = "Example Windows application with a very long display name for editing and browsing images"

type gallery struct {
	inputs   *patterns.Inputs
	cards    *patterns.Cards
	commands theme.CardActionsAppearance

	form                                *patterns.Form
	toolbar                             *patterns.Toolbar
	characterList                       patterns.VirtualListState
	tagSuggestionOpen                   bool
	tagSuggestionActive                 int
	theme, mode, fixture, state         string
	choice, query, searchMode, filter   *ui.Signal[string]
	settingEnabled                      *ui.Signal[bool]
	emojiTab                            *ui.Signal[string]
	historyList                         patterns.VirtualListState
	historySelected                     int
	previewImage                        controls.ImageViewport
	previewOpacity                      float64
	previewPinned                       bool
	ocrExpanded                         bool
	wheelCount                          int
	resizeDirection                     controls.ResizeDirection
	dialog, disclosure, help, visible   *ui.Signal[bool]
	focusTagName                        bool
	active                              *ui.Set[string]
	entryName, searchTerms, idle, notes string
	groupOpen                           *ui.Signal[bool]
	colorChoice, channelChoice          *ui.Signal[string]
	bindings                            []string
}

// fixturePadding matches the Web gallery layout in both color modes.
func (g *gallery) fixturePadding() [4]float32 {
	switch g.theme {
	case "retro":
		return [4]float32{22, 22, 20, 22}
	case "liquid-glass", "macos", "scifi":
		return [4]float32{21, 21, 20, 21}
	default:
		return [4]float32{20, 20, 20, 20}
	}
}

func (g *gallery) cardCommands(c *ui.Context, active bool) *patterns.CardCommands {
	return patterns.StyledCardCommands(c, []patterns.ToolbarAction{
		{Icon: controls.Glyph("Pin"), Label: "Pin", Active: active},
		{Icon: controls.Glyph("Tag"), Label: "Tags"},
		{Icon: controls.Glyph("X"), Label: "Delete"},
	}, &g.commands, "", nil)
}

func (g *gallery) dialogStyles() *patterns.Dialogs {
	return patterns.NewDialogs(nativerecipes.Dialog(g.theme, g.mode), nativerecipes.ScrollDialog(g.theme, g.mode), "", nil)
}

func (g *gallery) feedback() *patterns.Feedback {
	return patterns.NewFeedback(nativerecipes.Feedback(g.theme, g.mode), "", nil)
}

func (g *gallery) searchTools() *patterns.SearchTools {
	return patterns.NewSearchTools(nativerecipes.SearchTools(g.theme, g.mode), "", nil)
}

func (g *gallery) view() {
	c := ui.Current()
	preset := presets.Select(g.theme, g.mode)
	g.inputs = patterns.NewInputs(nativerecipes.Inputs(g.theme, g.mode), "", nil)
	if g.fixture == "quick-paste-panel" || g.fixture == "quick-paste-rings" {
		g.quickPasteFixture(c, preset)
		return
	}
	g.form = patterns.NewForm(nativerecipes.Form(g.theme, g.mode), "", nil)
	g.commands = nativerecipes.CardActions(g.theme, g.mode)
	host := patterns.CardHost{}
	if (g.fixture == "history-typography" && g.state == "custom") || (g.fixture == "history-rich-text" && g.state == "code-custom") {
		host.InterfaceFont, host.MonospaceFont = "Georgia", "Courier New"
	}
	g.cards = patterns.NewCards(nativerecipes.Cards(g.theme, g.mode), host)
	g.toolbar = patterns.NewToolbar(nativerecipes.Toolbar(g.theme, g.mode), "", nil)
	if g.fixture == "surface-opacity" {
		g.opacityFixture(c, preset)
		return
	}
	c.SetTheme(theme.Window(preset.Tokens(), g.mode == "dark"))
	if g.fixture == "character-panel" {
		g.characterPanelFixture(c, g.characters())
		return
	}
	padding := g.fixturePadding()
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Gap(14), s.Background(s.Palette.Background),
		s.Padding(padding[0], padding[1:]...)).Children(func() {
		if g.fixture == "gallery" {
			for _, name := range []string{"select", "search-bar", "filters", "highlight", "search-history", "disclosure", "help"} {
				g.renderFixture(name)
			}
			return
		}
		g.renderFixture(g.fixture)
	})
}

func (g *gallery) renderFixture(name string) {
	c := ui.Current()
	if g.parityFixture(c, name) {
		return
	}
	switch name {
	case "text-fields":
		labeled := func(label string, field func()) {
			ui.Column().Style(s.Gap(3)).Children(func() {
				g.form.Label(c, label)
				field()
			})
		}
		ui.Column().Style(s.Gap(8)).Children(func() {
			labeled("Entry name", func() { g.inputs.TextField(c, ui.NewSignal(g.entryName), "Clipboard entry name").Style(s.Width(330)) })
			labeled("Search terms", func() {
				g.inputs.TextField(c, ui.NewSignal(g.searchTerms), "Search entries").Placeholder("Filter by name").Style(s.Width(330))
			})
			labeled("Idle timeout", func() { g.inputs.NumberField(c, ui.NewSignal(g.idle), "Seconds").Style(s.Width(112)) })
			labeled("Notes", func() { g.inputs.TextArea(c, ui.NewSignal(g.notes), "Entry notes").Style(s.Width(330), s.Height(60)) })
		})
	case "context-menu":
		anchor := ui.ButtonBase().Label("Clipboard entry").Style(s.Width(185), s.Height(32))
		anchor.Children(func() { ui.Text("Clipboard entry").Style(s.FontSize(14), s.SingleLine(true)).PassThrough(true) })
		controls.AttachStyledContextMenu(c, anchor, ui.NewSignal(false), controls.ContextMenuOptions{
			Appearance: func() theme.ContextMenuAppearance { return nativerecipes.ContextMenu(g.theme, g.mode) },
		}, func() []controls.ContextAction {
			return []controls.ContextAction{
				{Label: "Copy"},
				{Label: "Text processing", Children: []controls.ContextAction{{Label: "Uppercase"}, {Label: "Lowercase"}, {Label: "Trim spaces"}}},
				{Label: "Privacy", Children: []controls.ContextAction{{Label: "Ignore this source"}, {Label: "Protect this source"}, {Label: "Manage rules"}}},
				{Label: "Delete"},
			}
		})
	case "attachment-preview":
		g.attachmentGallery(c)
	case "history-image":
		g.historyImages(c)
	case "history-ocr":
		g.historyOCR(c)
	case "preview-toolbar":
		g.previewToolbar(c)
	case "preview-image":
		g.imageViewport(c)
	case "preview-resize-handles", "wheel-hot-zone":
		g.inputRegion(c, name == "wheel-hot-zone")
	case "history-card-meta":
		g.cards.ItemCard(c, patterns.ContentCardOptions{
			Heading: "Editor", Detail: "12:30", Marked: true, Media: func(float32) {},
			Actions: patterns.StyledCardCommands(c, []patterns.ToolbarAction{{Icon: controls.Glyph("Tag"), Label: "Tags"}}, &g.commands, "", nil),
		})
	case "history-list":
		g.renderHistoryList(c)
	case "tag-suggestions":
		ui.Column().Style(s.Width(346)).Children(func() {
			names := []string{"Design", "Documents", "Work"}
			colors := map[string]s.Color{"Design": s.Hex("#ed7841"), "Documents": s.Hex("#687ee2"), "Work": s.Hex("#25a58b")}
			open, active := ui.NewSignal(g.tagSuggestionOpen), ui.NewSignal("")
			if index := g.tagSuggestionActive; index >= 0 && index < len(names) {
				active.Set(names[index])
			}
			options := controls.SearchSuggestionsOptions{
				Label: "Tags", Names: func() []string { return names }, Active: active,
				Color:    func(tag string) s.Color { return colors[tag] },
				OnSelect: func(tag string) { g.query.Set("tag:" + tag); open.Set(false) },
			}
			if g.state == "empty" {
				names = nil
				options.Status = func() string { return "No matching tags" }
				options.Retry = func() string { return "Retry loading tags" }
			}
			g.toolbar.Search(c, g.query, controls.SearchFieldOptions{Label: "Search clipboard", Placeholder: "Search clipboard",
				Popup: func(anchor ui.Element) {
					controls.StyledTagSuggestions(c, anchor, open, options, controls.TagSuggestionsStyle{
						Appearance: func() theme.TagSuggestionsAppearance { return nativerecipes.TagSuggestions(g.theme, g.mode) },
					})
				}}, nil, nil)
		})
	case "settings-rail":
		section := ui.NewSignal("appearance")
		if g.state == "selected" {
			section.Set("updates")
		}
		sections := []patterns.FormSection{
			{ID: "appearance", Label: "Appearance"}, {ID: "general", Label: "General"}, {ID: "updates", Label: "Software updates"},
		}
		if g.state == "long-label" {
			sections = append(sections, patterns.FormSection{ID: "applications", Label: "Default Applications and File Associations"})
		}
		g.form.Rail(c, "Settings", section.Get, sections, section.Set)
	case "settings-footer":
		g.form.Footer(c, "DezirClip 0.2", g.state == "compact", []patterns.FormCommand{
			{Label: "Feedback", Icon: controls.Glyph("MessageSquare")}, {Label: "Reset defaults", Icon: controls.Glyph("RotateCcw")},
		}, []patterns.FormCommand{{Label: "Official website"}, {Label: "GitHub", Icon: controls.Glyph("Github")}})
	case "settings-toggle":
		g.form.Toggle(c, g.settingEnabled, "Keep clipboard history")
	case "settings-toggle-help":
		width := float32(330)
		if g.state == "narrow" {
			width = 150
		}
		ui.Column().Style(s.Width(width), s.Gap(8)).Children(func() {
			g.form.ToggleField(c, patterns.FormRowOptions{}, g.settingEnabled, "Move pasted entries to top", "Setting help: Move pasted entries to top",
				"After pasting, move the item to the top of the list.", nil)
			winV := ui.NewSignal(false)
			g.form.ToggleField(c, patterns.FormRowOptions{}, winV, "Use Win+V", "Setting help: Use Win+V", "Use Win+V to open DezirClip.", func() bool { return true })
		})
	case "settings-keyboard-preview":
		fields := ui.Column().Style(s.Width(330), s.Gap(8))
		preview := ui.NewSignal(g.state == "enabled")
		fields.Children(func() {
			g.form.ToggleField(c, patterns.FormRowOptions{}, g.settingEnabled, "Arrow key selection", "Setting help: Arrow key selection",
				"Use arrow keys to select clipboard entries.", nil)
			g.form.ToggleField(c, patterns.FormRowOptions{Detail: true}, preview, "Preview keyboard selection", "Setting help: Preview keyboard selection",
				"Show the selected item's preview when using arrow keys.", func() bool { return !g.settingEnabled.Get() })
		})
	case "settings-slider":
		opacity := ui.NewSignal(g.previewOpacity)
		ui.Column().Style(s.Width(s.Fill), s.Padding(6, 0)).Children(func() {
			ui.Dynamic(func() { g.form.Label(c, fmt.Sprintf("Opacity %.0f%%", opacity.Get())) })
			g.inputs.Slider(opacity, 0, 100, 1, "Opacity").Style(s.Width(s.Percent(100)))
		})
	case "hotkey-binding":
		keys := g.form.Shortcuts("")
		chord := "Ctrl+Shift+V"
		draw := func() {
			options := patterns.ShortcutRowOptions{}
			if g.state == "conflict" {
				options.Error = "This shortcut is already in use."
			}
			keys.Row(c, "Quick Paste", options, func() {
				keys.Binding(c, patterns.ShortcutBindingOptions{Label: "Quick Paste", Value: func() string { return chord }, Placeholder: "Press a shortcut", Recording: func() bool { return g.state == "recording" }})
			})
		}
		if g.state == "narrow" {
			chord = "Ctrl+Alt+Shift+Super+NumpadSubtract"
			keys = g.form.Shortcuts("windows")
			ui.Column().Style(s.Width(230)).Children(draw)
		} else {
			draw()
		}
	case "hotkey-optional":
		keys := g.form.Shortcuts("")
		const label = "Privacy session shortcut"
		area := ui.Column().Style(s.Width(s.Fill))
		value := ui.NewSignal("Ctrl+Alt+P")
		area.Children(func() {
			options := patterns.ShortcutRowOptions{HelpLabel: "Setting help: " + label,
				Description: "Leave empty to keep this shortcut disabled.", ClearLabel: "Clear shortcut",
				CanClear: func() bool { return value.Get() != "" }, OnClear: func() { value.Set("") }}
			keys.Row(c, label, options, func() {
				keys.Binding(c, patterns.ShortcutBindingOptions{Label: label, Value: value.Get, Placeholder: "Not set"})
			})
		})
	case "scroll-to-top":
		ui.Column().Style(s.Width(s.Fill), s.Height(136)).Children(func() {
			ui.Text("Clipboard history").Style(s.FontSize(16))
			g.toolbar.ScrollToTopButton(c, "Scroll to top").Style(s.Position(s.Absolute), s.Right(16), s.Bottom(16))
		})
	case "character-search":
		g.toolbar.PanelSearch(g.query, controls.SearchFieldOptions{Label: "Search symbols", Placeholder: "Search symbols"})
	case "emoji-tabs":
		g.characters().CharacterTabs(c, []patterns.CharacterTab{
			{ID: "emoji", Label: "Emoji"}, {ID: "symbols", Label: "Symbols"}, {ID: "favorites", Label: "Favorites"},
		}, g.emojiTab, nil, nil)
	case "emoji-grid":
		size := c.Size()
		padding := g.fixturePadding()
		groups := []patterns.CharacterGroup{{Label: "Frequently used", Choices: []patterns.CharacterChoice{
			{Value: "😀"}, {Value: "😄"}, {Value: "😂"}, {Value: "🤣"}, {Value: "😊"}, {Value: "😍"},
			{Value: "😘"}, {Value: "😎"}, {Value: "🤔"}, {Value: "🔥"}, {Value: "✨"}, {Value: "👌"},
		}}}
		g.characters().CharacterList(c, &g.characterList, func() float32 { return size.Get().Width - padding[1] - padding[3] },
			func() []patterns.CharacterGroup { return groups }, "Emoji", "No results", nil, nil)
	case "clipboard-search":
		g.toolbar.Search(c, g.query, controls.SearchFieldOptions{Label: "搜索剪切板...", Placeholder: "搜索剪切板..."}, g.filter, []controls.FilterOption{
			{ID: "text", Label: "文本"}, {ID: "image", Label: "图片"}, {ID: "file", Label: "文件"}, {ID: "url", Label: "URL"},
			{ID: "code", Label: "代码"}, {ID: "video", Label: "视频"}, {ID: "rich_text", Label: "富文本"},
		})
	case "app-header":
		pinned, settings := ui.NewSignal(g.state == "pinned"), ui.NewSignal(g.state == "settings")
		g.toolbar.Header(c, func() patterns.ToolbarOptions {
			pin := patterns.ToolbarAction{Icon: controls.Glyph("Pin"), Label: "Pin", Active: pinned.Get(), Run: func() { pinned.Set(!pinned.Peek()) }}
			if pin.Active {
				pin.Icon = controls.Glyph("PinOff")
			}
			chrome := patterns.ToolbarOptions{Title: "DezirClip", Actions: []patterns.ToolbarAction{pin}}
			if settings.Get() {
				chrome.Title = "Settings"
				chrome.Leading = &patterns.ToolbarAction{Icon: controls.Glyph("ChevronLeft"), Label: "Back", Run: func() { settings.Set(false) }}
			} else {
				chrome.Actions = append(chrome.Actions, patterns.ToolbarAction{Icon: controls.Glyph("Trash2"), Label: "Clear History"},
					patterns.ToolbarAction{Icon: controls.Glyph("Tag"), Label: "Tag Manager"}, patterns.ToolbarAction{Icon: controls.Glyph("Smile"), Label: "Emoji"},
					patterns.ToolbarAction{Icon: controls.Glyph("Settings"), Label: "Settings", Run: func() { settings.Set(true) }})
			}
			chrome.Actions = append(chrome.Actions, patterns.ToolbarAction{Icon: controls.Glyph("X"), Label: "Hide"})
			return chrome
		}, func() {
			ui.Show(func() bool { return !settings.Get() }, func() {
				g.toolbar.Search(c, g.query, controls.SearchFieldOptions{Label: "Search clipboard...", Placeholder: "Search clipboard..."}, g.filter, []controls.FilterOption{{ID: "text", Label: "Text"}, {ID: "image", Label: "Image"}, {ID: "file", Label: "File"}})
			})
		})
	case "history-tags":
		tagSize := float32(10)
		if g.state == "large" {
			tagSize = 15
		}
		g.cards.ItemCard(c, patterns.ContentCardOptions{Heading: "Editor", Detail: "12:30", Summary: "Saved from Editor",
			Compact: g.state == "compact", BadgeSize: tagSize,
			Actions: g.cardCommands(c, false),
			Badges: []patterns.ItemCardBadge{
				{Name: "Work", Color: s.RGB(36, 94, 214)}, {Name: "Reference", Color: s.RGB(124, 55, 124)},
			}})
	case "history-card":
		active := strings.Contains(g.state, "active")
		g.cards.ItemCard(c, patterns.ContentCardOptions{Heading: "Editor", Detail: "12:30",
			Summary: "Copied from the active editor", Selected: g.state == "selected",
			Marked: g.state == "pinned", Compact: strings.HasPrefix(g.state, "compact"),
			Actions: g.cardCommands(c, active)})
	case "select":
		g.inputs.Select(c, g.choice, "Color mode", []patterns.SelectOption{
			{Value: "system", Label: "System"},
			{Value: "light", Label: "Light"},
			{Value: "dark", Label: "Dark"},
			{Value: "disabled", Label: "Unavailable", Disabled: true},
		}, g.state == "disabled")
	case "search-bar":
		message := ""
		if g.state == "error" {
			message = "Search unavailable"
		}
		g.searchTools().SearchBar(c, patterns.SearchOptions{Query: g.query, Mode: g.searchMode,
			Modes: []patterns.SearchMode{{ID: "fts", Label: "FTS5"}, {ID: "fuzzy", Label: "模糊"}, {ID: "regex", Label: "正则"}},
			Label: "Search", Placeholder: "搜索剪贴板内容...", ClearLabel: "清除", Error: message, Results: 1, Loading: g.state == "loading"}, func(count int) string { return fmt.Sprintf("找到 %d 条结果", count) })
	case "filters":
		g.searchTools().Filters(c, []patterns.FilterOption{
			{ID: "text", Label: "Text", Count: 7}, {ID: "image", Label: "Image", Count: 2}, {ID: "file", Label: "File", Count: 1},
		}, g.active, "All", "Clear")
	case "highlight":
		g.searchTools().MatchHighlight(c, "Clipboard history", "history")
	case "search-history":
		var entries []string
		if g.state != "empty" {
			entries = []string{"Clipboard", "Documents"}
		}
		g.searchTools().SearchHistory(c, entries, "No recent searches", g.query.Set)
	case "disclosure":
		g.form.Disclosure(c, "Software updates", g.disclosure, func() { ui.Text("Preview channel").Style(s.FontSize(16)) })
	case "help":
		g.form.Help(c, "Setting help: Software updates", g.help, "Updates are checked when the app starts.")
	case "progress":
		ui.Show(g.visible, func() {
			g.feedback().ProgressToast(c, "Importing", 0.6, g.state, "Dismiss", func() { g.visible.Set(false) })
		})
	case "toast":
		g.feedback().Toast(c, "Copied to clipboard")
	case "confirm":
		g.dialogStyles().Confirmation(c, g.dialog, patterns.ConfirmationOptions{
			DialogViewOptions: patterns.DialogViewOptions{Title: "Clear history", Layout: patterns.ConfirmationDialog},
			Message:           "Clear all unpinned entries?", CancelLabel: "Cancel", ConfirmLabel: "Clear", Confirm: func() { g.dialog.Set(false) },
		})
	case "tag-dialog":
		dialogs := g.dialogStyles()
		if strings.HasPrefix(g.state, "delete-") {
			dialogs.Confirmation(c, g.dialog, patterns.ConfirmationOptions{
				DialogViewOptions: patterns.DialogViewOptions{Title: "Delete this entry?", CloseLabel: "Close", Busy: func() bool { return g.state == "delete-busy" }},
				Message:           "Are you sure you want to delete this record?", CancelLabel: "Cancel", ConfirmLabel: "Delete", Confirm: func() { g.dialog.Set(false) },
			})
			return
		}
		busy := func() bool { return g.state == "busy" }
		dialogs.DialogView(c, g.dialog, patterns.DialogViewOptions{Title: "Create tag", CloseLabel: "Close", Busy: busy}, func() {
			field := dialogs.NameField(c, g.query, "Name", busy)
			if g.focusTagName {
				field.AutoFocus()
				g.focusTagName = false
			}
		}, nil)
	default:
		ui.Text("Unknown component: " + name)
	}
}

func (g *gallery) prepare(tester *ui.Tester) error {
	if g.fixture == "emoji-tabs" {
		active := "Emoji"
		if g.state == "symbols" {
			active = "Symbols"
		} else if g.state == "favorites" {
			active = "Favorites"
		}
		for _, label := range []string{"Emoji", "Symbols", "Favorites"} {
			tab, ok := tester.AccessByRole(ui.RoleTab, label)
			if !ok || tab.Selected != (active == label) {
				return fmt.Errorf("wrong character tab label or state for %s", label)
			}
		}
		return nil
	}
	var hoverLabel string
	switch g.fixture + "/" + g.state {
	case "preview-toolbar/hover":
		hoverLabel = "Pin preview"
	case "preview-toolbar/pinned-hover":
		hoverLabel = "Close preview"
	case "preview-toolbar/pinned-actual-hover":
		hoverLabel = "Actual size"
	case "settings-footer/hover-card":
		hoverLabel = "Feedback"
	case "settings-footer/hover-link":
		hoverLabel = "Official website"
	case "settings-section-card/stack-hover":
		hoverLabel = "General settings"
	case "settings-section-card/stack-open":
		if err := tester.Click("General settings"); err != nil {
			return err
		}
		tester.Advance(250 * time.Millisecond)
		return nil
	}
	if hoverLabel != "" {
		bounds, ok := tester.Find(hoverLabel)
		if !ok {
			return fmt.Errorf("hover target %q is absent", hoverLabel)
		}
		tester.MoveTo(ui.Point{X: bounds.X + bounds.W/2, Y: bounds.Y + bounds.H/2})
		if tester.Cursor() != s.CursorPointer {
			return fmt.Errorf("hover target %q should show a hand cursor", hoverLabel)
		}
		tester.Advance(120 * time.Millisecond)
		return nil
	}
	if g.fixture == "settings-update-actions" && g.state == "hover" {
		bounds, ok := tester.Find("Check now")
		if !ok {
			return fmt.Errorf("missing update check action")
		}
		tester.MoveTo(ui.Point{X: bounds.X + bounds.W/2, Y: bounds.Y + bounds.H/2})
		return nil
	}
	if g.fixture == "hotkey-optional" {
		if _, visible := tester.Find("Clear shortcut"); visible {
			return fmt.Errorf("the optional shortcut shows a clear action before opening help")
		}
		if g.state == "options" {
			if err := tester.Click("Setting help: Privacy session shortcut"); err != nil {
				return err
			}
			tester.MoveTo(ui.Point{X: 450, Y: 390})
		}
	}
	if g.state == "resized" && (g.fixture == "privacy-detection" || g.fixture == "privacy-rules") {
		label := "Patterns"
		if g.fixture == "privacy-rules" {
			label = "Excluded applications"
		}
		before, ok := tester.Find(label)
		if !ok {
			return fmt.Errorf("no privacy textarea named %s", label)
		}
		x, y := before.X+before.W-5, before.Y+before.H-5
		const delta = 40
		tester.Press(ui.Point{X: x, Y: y}, 0)
		tester.MoveTo(ui.Point{X: x - 24, Y: y + delta})
		tester.Release(ui.Point{X: x - 24, Y: y + delta})
		after, found := tester.Find(label)
		dw, dh := after.W-before.W, after.H-before.H
		if !found || dw < -0.5 || dw > 0.5 || dh < delta-0.5 || dh > delta+0.5 {
			return fmt.Errorf("privacy textarea %s did not resize vertically: before %+v, after %+v", label, before, after)
		}
	}
	if g.fixture == "privacy-rules" && g.state == "focus-exclusions" {
		return tester.Click("Excluded applications")
	}
	if g.fixture == "privacy-detection" && g.state == "focus" {
		return tester.Click("Patterns")
	}
	if g.fixture == "settings-toggle-help" && (g.state == "expanded" || g.state == "narrow") {
		if err := tester.Click("Setting help: Move pasted entries to top"); err != nil {
			return err
		}
		tester.MoveTo(ui.Point{X: 450, Y: 390})
	}
	if g.fixture == "character-panel" && g.state == "after-scroll" {
		tester.Scroll(ui.Point{X: 270, Y: 185}, 0, 2000)
		tester.Scroll(ui.Point{X: 270, Y: 185}, 0, 2000)
	}
	if g.fixture == "history-ocr" && strings.HasSuffix(g.state, "expanded") {
		if err := tester.Click("Toggle OCR text"); err != nil {
			return err
		}
		tester.MoveTo(ui.Point{X: 450, Y: 390})
		return nil
	}
	if g.fixture == "backup-dialog" && g.state == "replace-confirmed" {
		const label = "Confirm replacing clipboard history"
		check := func(confirmed bool) error {
			tester.Frame()
			field, ok := tester.AccessNamed(label)
			if !ok || field.Checked != confirmed {
				return fmt.Errorf("expected replacement checkbox checked=%t", confirmed)
			}
			for _, node := range tester.AccessAll() {
				if node.Role == ui.RoleButton && node.Name == "Import clipboard history" {
					if node.Disabled == confirmed {
						return fmt.Errorf("import button disabled=%t after confirmation=%t", node.Disabled, confirmed)
					}
					return nil
				}
			}
			return fmt.Errorf("missing import button")
		}
		if err := check(false); err != nil {
			return err
		}
		if err := tester.Click(label); err != nil {
			return err
		}
		if err := check(true); err != nil {
			return err
		}
		tester.MoveTo(ui.Point{X: 4, Y: 4})
		return nil
	}
	if g.fixture == "settings-data" && (g.state == "hover-path" || g.state == "hover-action") {
		label := "C:/Example/Documents/Clipboard/profile.db"
		if g.state == "hover-action" {
			label = "Export data"
		}
		bounds, ok := tester.Find(label)
		if !ok {
			return fmt.Errorf("missing data settings hover target %q", label)
		}
		tester.MoveTo(ui.Point{X: bounds.X + bounds.W/2, Y: bounds.Y + bounds.H/2})
		return nil
	}
	if g.fixture == "settings-field" && g.state == "expanded" {
		return tester.Click("Setting help: Interface font")
	}
	g.form = patterns.NewForm(nativerecipes.Form(g.theme, g.mode), "", nil)
	g.commands = nativerecipes.CardActions(g.theme, g.mode)
	host := patterns.CardHost{}
	if (g.fixture == "history-typography" && g.state == "custom") || (g.fixture == "history-rich-text" && g.state == "code-custom") {
		host.InterfaceFont, host.MonospaceFont = "Georgia", "Courier New"
	}
	g.cards = patterns.NewCards(nativerecipes.Cards(g.theme, g.mode), host)
	g.toolbar = patterns.NewToolbar(nativerecipes.Toolbar(g.theme, g.mode), "", nil)
	if g.fixture == "surface-opacity" {
		return tester.Click("Color mode")
	}
	if g.fixture == "emoji-favorites" {
		message := "Drag to add emoji"
		switch g.state {
		case "empty":
			message = "No emoji yet"
		case "drop":
			message = "Drop images here"
		}
		if !tester.HasText(message) {
			return fmt.Errorf("favorite gallery did not show %q", message)
		}
		if g.state == "hover" {
			target, ok := tester.Find("Add emoji")
			if !ok {
				return fmt.Errorf("favorite add tile is missing")
			}
			tester.MoveTo(ui.Point{X: target.X + target.W/2, Y: target.Y + target.H/2})
			return nil
		}
		if g.state != "default" {
			return nil
		}
		if err := tester.RightClick("Example image"); err != nil {
			return err
		}
		tester.MoveTo(ui.Point{X: 450, Y: 390})
		return nil
	}
	if g.fixture == "context-menu" {
		tester.RightClickAt(ui.Point{X: 72, Y: 43})
		if g.state != "default" {
			label := "Privacy"
			if g.state == "text" {
				label = "Text processing"
			}
			previous, _ := tester.Find("Delete")
			bounds, ok := tester.Find(label)
			if !ok {
				return fmt.Errorf("submenu trigger absent: %s", label)
			}
			if g.state == "privacy" {
				// Pointer-opened menus may start without a focused row.
				if !tester.Focused("Copy") {
					tester.Key(0, ui.KeyDown)
				}
				if !tester.Focused("Copy") {
					return fmt.Errorf("keyboard did not reach the first context action")
				}
				tester.Key(0, ui.KeyDown)
				tester.Key(0, ui.KeyDown)
				tester.Key(0, ui.KeyRight)
				if !tester.Focused("Ignore this source") {
					return fmt.Errorf("keyboard did not focus the first privacy action")
				}
			} else {
				tester.MoveTo(ui.Point{X: bounds.X + bounds.W/2, Y: bounds.Y + bounds.H/2})
			}
			if later, _ := tester.Find("Delete"); previous != later {
				return fmt.Errorf("opening a submenu moved the following root item")
			}
		}
		return nil
	}
	if g.fixture == "text-fields" && g.state == "focus-text" {
		return tester.Click("Clipboard entry name")
	}
	if g.fixture == "settings-slider" && g.state == "keyboard" {
		tester.Key(0, ui.KeyTab)
		tester.Key(0, ui.KeyRight)
		tester.Frame()
		if !tester.HasText("Opacity 73%") {
			return fmt.Errorf("slider did not display 73%% after one keyboard step, got %v", tester.Texts())
		}
		return nil
	}
	if g.fixture == "clipboard-search" && g.state == "selected" {
		if err := tester.Click("图片"); err != nil {
			return err
		}
		if g.filter.Peek() != "image" {
			return fmt.Errorf("image filter did not become selected")
		}
		return nil
	}
	if g.fixture == "font-select" && g.state == "keyboard-long" {
		tester.Key(0, ui.KeyTab)
		tester.Key(0, ui.KeyEnter)
		row, ok := tester.Find("Example family 29")
		if !ok || row.H <= 0 || row.Y+row.H > 420 {
			return fmt.Errorf("the keyboard did not reveal the current font's part of the menu")
		}
	}
	if g.fixture == "font-select" && g.state == "open" {
		value, ok := tester.Find("Georgia")
		if !ok {
			return fmt.Errorf("the current font selection is missing")
		}
		tester.ClickAt(ui.Point{X: value.X + value.W/2, Y: value.Y + value.H/2})
		if _, found := tester.Find("Courier New"); !found {
			return fmt.Errorf("the font menu did not show the font choices")
		}
	}
	if g.fixture == "search-select" && g.state != "default" {
		if g.state == "app-inherited" {
			if !tester.HasText("Follow text setting (Example Editor)") {
				return fmt.Errorf("the inherited application was not displayed")
			}
			return nil
		}
		if g.state == "app-same-name" {
			if err := tester.Click("Code"); err != nil {
				return err
			}
			if !tester.HasText("Code Editor (C:/Apps/CodeEditor.exe)") || !tester.HasText("Code Editor (D:/Portable/CodeEditor.exe)") {
				return fmt.Errorf("same-name applications were not distinguished by path")
			}
			return nil
		}
		field, _ := tester.Find("Images")
		if err := tester.Click("Images"); err != nil {
			return err
		}
		if g.state == "long-options" {
			row, ok := tester.Find(longApplicationLabel)
			if !ok || row.H <= field.H || row.X < field.X || row.X+row.W > field.X+field.W+1 {
				return fmt.Errorf("long option does not wrap within its field: row=%+v field=%+v", row, field)
			}
			return nil
		}
		if g.state == "empty" {
			tester.Type("zzzz0000")
			if _, found := tester.Find("No matching applications"); !found {
				return fmt.Errorf("no-results notice did not appear")
			}
		} else {
			query, label := "viewer", "Photo Viewer"
			if g.state == "typo" {
				query = "Photo Veiwer"
			} else if g.state == "accented-app" {
				query, label = "Cafe Editeur", "Café Éditeur"
			}
			tester.Type(query)
			if _, found := tester.Find(label); !found {
				return fmt.Errorf("filtered application did not appear")
			}
		}
		return nil
	}
	switch g.state {
	case "compact", "compact-hover", "compact-active-hover", "compact-action-hover",
		"compact-action-pressed", "compact-active-pressed", "action-hover", "active-hover",
		"action-pressed", "active-pressed":
		if g.fixture != "history-card" {
			break
		}
		duration := time.Duration(presets.Select(g.theme, g.mode).Tokens().TransitionMs) * time.Millisecond
		if strings.HasPrefix(g.state, "compact") {
			if _, ok := tester.AccessNamed("Pin"); ok {
				return fmt.Errorf("compact toolbar was present before hovering")
			}
			if g.state == "compact" {
				break
			}
			bounds, ok := tester.Find("Copied from the active editor")
			if !ok {
				return fmt.Errorf("history card is absent")
			}
			tester.MoveTo(ui.Point{X: bounds.X + 40, Y: bounds.Y + bounds.H/2})
			tester.Advance(duration)
		}
		pin, ok := tester.Find("Pin")
		action, exposed := tester.AccessNamed("Pin")
		if !ok || !exposed || action.Disabled {
			return fmt.Errorf("toolbar was absent in %s", g.state)
		}
		if g.state != "compact-hover" {
			tester.MoveTo(ui.Point{X: pin.X + pin.W/2, Y: pin.Y + pin.H/2})
			if strings.HasSuffix(g.state, "pressed") {
				tester.Press(ui.Point{X: pin.X + pin.W/2, Y: pin.Y + pin.H/2}, 0)
			}
			tester.Advance(duration)
		}
	case "southeast", "scrolled":
		bounds, ok := tester.Find("Input target")
		if !ok {
			return fmt.Errorf("input target is absent")
		}
		if g.state == "southeast" {
			tester.Press(ui.Point{X: bounds.X + bounds.W - 4, Y: bounds.Y + bounds.H - 4}, 0)
			tester.Release(ui.Point{X: bounds.X + bounds.W - 4, Y: bounds.Y + bounds.H - 4})
		} else {
			tester.MoveTo(ui.Point{X: bounds.X + 20, Y: bounds.Y + 20})
			tester.Scroll(ui.Point{X: bounds.X + 20, Y: bounds.Y + 20}, 0, 52)
		}
	case "expanded":
		if g.fixture == "disclosure" {
			return tester.Click("Software updates")
		}
		if g.fixture == "help" {
			return tester.Click("Setting help: Software updates")
		}
	case "hover":
		label := "System"
		if g.fixture == "scroll-to-top" {
			label = "Scroll to top"
		}
		bounds, ok := tester.Find(label)
		if !ok {
			return fmt.Errorf("hover target %q is absent", label)
		}
		tester.MoveTo(ui.Point{X: bounds.X + bounds.W/2, Y: bounds.Y + bounds.H/2})
	case "focus":
		tester.Key(0, ui.KeyTab)
	case "popup":
		return tester.Click("System")
	}
	return nil
}

func run() error {
	g := gallery{
		choice: ui.NewSignal("system"), query: ui.NewSignal(""), filter: ui.NewSignal(""), searchMode: ui.NewSignal("fts"),
		dialog: ui.NewSignal(true), visible: ui.NewSignal(true), disclosure: ui.NewSignal(false), help: ui.NewSignal(false),
		previewOpacity: 72, active: ui.NewSet[string](),
	}
	g.active.Add("text")
	g.entryName, g.idle, g.notes = "Release checklist", "30", "First line\nSecond line"
	flag.StringVar(&g.theme, "theme", "mica", "built-in theme")
	flag.StringVar(&g.mode, "mode", "light", "color mode")
	flag.StringVar(&g.fixture, "fixture", "gallery", "component to render")
	flag.StringVar(&g.state, "state", "default", "component state")
	output := flag.String("output", "", "write a software-rendered PNG to this file")
	inspect := flag.Bool("inspect", false, "write rendered text labels as JSON")
	flag.Parse()
	g.tagSuggestionOpen, g.tagSuggestionActive = true, -1
	if g.fixture == "tag-suggestions" && g.state == "active" {
		g.tagSuggestionActive = 1
		g.query.Set("tag:Documents")
	}
	if g.fixture == "search-select" {
		g.choice.Set("")
	}
	g.groupOpen = ui.NewSignal(g.state == "expanded")
	g.form = patterns.NewForm(nativerecipes.Form(g.theme, g.mode), "", nil)
	g.commands = nativerecipes.CardActions(g.theme, g.mode)
	host := patterns.CardHost{}
	if (g.fixture == "history-typography" && g.state == "custom") || (g.fixture == "history-rich-text" && g.state == "code-custom") {
		host.InterfaceFont, host.MonospaceFont = "Georgia", "Courier New"
	}
	g.cards = patterns.NewCards(nativerecipes.Cards(g.theme, g.mode), host)
	g.toolbar = patterns.NewToolbar(nativerecipes.Toolbar(g.theme, g.mode), "", nil)
	if g.fixture == "surface-opacity" {
		g.groupOpen.Set(true)
		g.choice.Set("system")
	}
	g.colorChoice, g.channelChoice = ui.NewSignal("light"), ui.NewSignal("preview")
	g.bindings = []string{"Super+V"}
	if g.state == "multiple" || g.state == "win-v" {
		g.bindings = append(g.bindings, "Ctrl+Shift+V")
	}
	if g.state == "extended" {
		g.bindings = []string{"Ctrl+1", "Ctrl+Numpad1", "Alt+Semicolon"}
	}
	g.settingEnabled = ui.NewSignal(g.state == "enabled" || g.fixture == "settings-toggle-help")
	g.emojiTab = ui.NewSignal("emoji")
	if g.state == "favorites" || g.state == "symbols" {
		g.emojiTab.Set(g.state)
	}
	g.historySelected = -1
	if g.fixture == "history-list" && g.state == "selected" {
		g.historySelected = 1
	}
	if g.fixture == "preview-toolbar" {
		g.previewPinned = strings.HasPrefix(g.state, "pinned")
	}
	if g.fixture == "preview-image" && g.state == "zoomed" {
		g.previewImage.SetZoom(2)
	}
	if g.state == "filled" {
		g.query.Set("Clipboard")
	}
	if g.fixture == "tag-dialog" {
		g.query.Set("Work")
		g.focusTagName = true
	}
	width, height := 560, 420
	if g.fixture == "quick-paste-rings" {
		width, height = 440, 440
		if g.state == "top" {
			height = 224
		} else if g.state != "full" {
			width = 224
		}
	}
	if *output != "" {
		tester := ui.NewTester(g.view, float32(width), float32(height))
		tester.SetDark(g.mode == "dark")
		if err := g.prepare(tester); err != nil {
			return err
		}
		if g.state == "expanded" {
			tester.MoveTo(ui.Point{X: 450, Y: 390})
		}
		settle := time.Second
		if strings.HasSuffix(g.state, "hover") || g.fixture == "context-menu" {
			settle = 220 * time.Millisecond
		}
		tester.Advance(settle)
		if *inspect {
			var result any = tester.Texts()
			if g.fixture == "character-search" {
				field, ok := tester.AccessByRole(ui.RoleTextField, "Search symbols")
				if !ok || field.Value != g.query.Peek() {
					return fmt.Errorf("character search input missing or stale: %q", field.Value)
				}
				result = struct {
					Texts []string
					Query string
				}{[]string{field.Name}, field.Value}
			}
			if g.fixture == "settings-toggle-help" && g.state == "narrow" {
				label, _ := tester.Find("Move pasted entries to top")
				description, _ := tester.Find("After pasting, move the item to the top of the list.")
				result = struct {
					Texts       []string
					Label       ui.Rect
					Description ui.Rect
				}{tester.Texts(), label, description}
			}
			if g.fixture == "history-typography" || g.fixture == "history-preview-status" {
				names := make([]string, 0, 5)
				if g.fixture == "history-typography" {
					for _, sample := range historyTypographySamples {
						names = append(names, sample.name)
					}
				} else {
					for _, sample := range historyPreviewStatusSamples {
						names = append(names, sample.name)
					}
				}
				cards := make(map[string]ui.Rect, len(names))
				for _, name := range names {
					bounds, ok := tester.Find(name)
					if !ok {
						return fmt.Errorf("no history card named %s", name)
					}
					cards[name] = bounds
				}
				result = struct {
					Texts []string
					Cards map[string]ui.Rect
				}{tester.Texts(), cards}
			} else if g.fixture == "settings-section-card" && strings.HasPrefix(g.state, "stack") {
				headers := make(map[string]ui.Rect, 3)
				for _, label := range []string{"General settings", "Clipboard settings", "Privacy settings"} {
					bounds, ok := tester.Find(label)
					if !ok {
						return fmt.Errorf("missing settings header %s", label)
					}
					headers[label] = bounds
				}
				result = struct {
					Texts   []string
					Headers map[string]ui.Rect
				}{tester.Texts(), headers}
			} else if g.fixture == "privacy-detection" {
				options := make(map[string]ui.Rect, 5)
				for _, label := range []string{"Phone numbers", "Identity numbers", "Email addresses", "Secrets", "Strong passwords", "Patterns"} {
					bounds, ok := tester.Find(label)
					if !ok {
						return fmt.Errorf("no privacy detection control named %s", label)
					}
					options[label] = bounds
				}
				result = struct {
					Texts   []string
					Options map[string]ui.Rect
				}{tester.Texts(), options}
			} else if g.fixture == "history-image" || g.fixture == "attachment-preview" || g.fixture == "history-rich-text" {
				result = inspectMediaCards(g.fixture, tester)
			}
			if err := json.NewEncoder(os.Stdout).Encode(result); err != nil {
				return err
			}
		}
		file, err := os.Create(*output)
		if err != nil {
			return err
		}
		encodeErr := png.Encode(file, tester.Image())
		closeErr := file.Close()
		if encodeErr != nil {
			return fmt.Errorf("write gallery image: %w", encodeErr)
		}
		return closeErr
	}
	mygo.App.WhenReady(func() {
		mygo.NewWindow(mygo.WindowOptions{Title: "Deziro UI Components", Width: width, Height: height, Content: ui.View(g.view)})
	})
	return mygo.App.Run()
}

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}
