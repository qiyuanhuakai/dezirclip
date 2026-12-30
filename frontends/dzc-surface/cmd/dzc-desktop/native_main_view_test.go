package main

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/color"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/backuprestore"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/defaultapps"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/history"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/taglibrary"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/internal/desktop/application"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/internal/desktop/native"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/patterns"
)

var backupTestAuthority = backuprestore.Authority{HostInstanceID: "fixture", Epoch: 4}

func TestNativeHistoryUsesResponsiveAttachmentGallery(t *testing.T) {
	window := nativeMain{theme: "macos", mode: "light", preferences: map[string]string{"app.language": "en"}}
	setHistoryRows(&window.history, []protocol.DesktopEntry{
		{Id: 1, Timestamp: 1, SourceApp: "Fixture", ContentType: "files", Preview: "Test attachment group", Tags: []string{}},
	})
	bitmap := ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 160, 96)))
	load := window.cardMedia.Begin(t.Context(), window.cardKey(window.history.Row(0)))
	window.cardMedia.Complete(load, nativeCardMedia{attachments: []patterns.PreviewAttachment{
		{Name: "First.png", Bitmap: bitmap}, {Name: "Second.png", Bitmap: bitmap},
		{Name: "Notes.pdf"}, {Name: "Archive.zip"}, {Name: "Planning.xlsx"},
	}})
	tester := ui.NewTester(window.windowContent(), 350, 420)
	for _, label := range []string{"First.png", "Second.png", "Notes.pdf", "…"} {
		if bounds, ok := tester.Find(label); !ok || bounds.H <= 0 {
			t.Errorf("wide gallery is missing %s", label)
		}
	}
	tester.Resize(240, 420)
	if _, ok := tester.Find("Second.png"); ok {
		t.Fatal("the narrow history card kept a second ordinary-mode thumbnail")
	}
	window.applySavedSetting("app.compact_mode", "true")
	window.syncNativeView()
	window.syncHistoryView()
	tester.Frame()
	if _, ok := tester.Find("Second.png"); !ok {
		t.Fatal("the compact gallery did not use the narrower thumbnail columns")
	}
	setHistoryRowTags(&window.history, 0, nil)
	window.syncHistoryRow(1)
	tester.Frame()
	if _, ok := tester.Find("First.png"); ok {
		t.Fatal("the protected history card displayed a cached attachment")
	}
}

func TestNativeMainDrawsSavedCustomPalette(t *testing.T) {
	catalog, err := json.Marshal([]protocol.DesktopThemePackage{{
		Format: "dezirclip-theme", Version: 1, Id: "forest", Name: "Forest", Base: "mica",
		Css: `.theme-custom { --dc-surface-window: #edf3ed; --dc-text-primary: #203b2a; }
			.theme-custom.dark-mode { --dc-surface-window: #17251c; --dc-text-primary: #edf6eb; }`,
	}})
	if err != nil {
		t.Fatal(err)
	}
	window := nativeMain{mode: "light"}
	window.configureThemes("custom:forest", string(catalog), "")
	window.theme = "custom:forest"
	window.preferences = map[string]string{"app.custom_themes": string(catalog), "app.surface_opacity": "100"}
	tester := ui.NewTester(window.windowContent(), 360, 400)
	for _, test := range []struct {
		mode string
		rgb  [3]uint8
	}{
		{"light", [3]uint8{237, 243, 237}},
		{"dark", [3]uint8{23, 37, 28}},
	} {
		window.mode = test.mode
		window.syncNativeView()
		tester.Frame()
		pixel := tester.Image().RGBAAt(340, 380)
		if [3]uint8{pixel.R, pixel.G, pixel.B} != test.rgb || pixel.A != 255 {
			t.Fatalf("%s shell pixel = %v, want opaque %v", test.mode, pixel, test.rgb)
		}
	}
	window.configureThemes("custom:forest", "[]", "")
	if window.importedTheme != nil || window.preset().Tokens().Background == "#17251c" {
		t.Fatal("removed theme remained active")
	}
}

func TestNativeMainColorMode(t *testing.T) {
	for _, systemDark := range []bool{false, true} {
		window := nativeMain{systemDark: systemDark}
		system := "light"
		if systemDark {
			system = "dark"
		}
		for preference, want := range map[string]string{"light": "light", "dark": "dark", "system": system, "": system} {
			if got := window.colorMode(map[string]string{"app.color_mode": preference}); got != want {
				t.Errorf("systemDark=%t, setting=%q: mode = %q, want %q", systemDark, preference, got, want)
			}
		}
	}
}

func TestNativeMainHeaderOrderAndSettingsClose(t *testing.T) {
	t.Setenv("XDG_SESSION_TYPE", "x11")
	t.Setenv("WAYLAND_DISPLAY", "")
	t.Setenv("WAYLAND_SOCKET", "")
	n := &nativeMain{preferences: map[string]string{"app.language": "en", "app.emoji_panel_enabled": "true"}}
	view := ui.NewTester(n.windowContent(), 700, 360)
	labels := []string{"Keep on top", "Clear History", "Tags", "Emoji", "Settings", "Hide"}
	x := float32(-1)
	for _, label := range labels {
		bounds, ok := view.Find(label)
		if !ok || bounds.X <= x {
			t.Fatalf("toolbar action %q is absent or out of order: %+v", label, bounds)
		}
		x = bounds.X
	}
	if view.HasText("Add Item") {
		t.Fatal("the add-entry action replaced the clear-history action")
	}
	if runtime.GOOS == "linux" {
		t.Setenv("XDG_SESSION_TYPE", "wayland")
		n = &nativeMain{preferences: n.preferences}
		view = ui.NewTester(n.windowContent(), 700, 360)
		if _, ok := view.Find("Keep window visible when unfocused"); !ok {
			t.Fatal("the Wayland pin action did not describe its focus behavior")
		}
	}
	if err := view.Click("Settings"); err != nil {
		t.Fatal(err)
	}
	if err := view.Click("Close"); err != nil || n.showSettings {
		t.Fatalf("settings close did not return to history: %v", err)
	}
}

func TestNativeWideSettingsScroll(t *testing.T) {
	n := nativeMain{showSettings: true, settingsSection: "clipboard", preferences: map[string]string{"app.language": "en"}}
	view := ui.NewTester(n.windowContent(), 740, 310)
	view.Scroll(ui.Point{X: 400, Y: 175}, 0, 280)
	if n.settingsScroll.Y() <= 0 {
		t.Fatalf("wide settings did not scroll inside the detail pane: %+v", n.settingsScroll)
	}
	offset := n.settingsScroll.Y()
	n.applySavedSetting("app.deduplicate", "false")
	view.Frame()
	if n.settingsSection != "clipboard" || n.settingsScroll.Y() != offset {
		t.Fatalf("changing a clipboard switch moved the settings viewport: %v to %v", offset, n.settingsScroll.Y())
	}
	if nav, ok := view.Find("Privacy"); !ok || nav.X > 170 || nav.Y < 0 {
		t.Fatalf("settings navigation moved with the detail pane: %+v", nav)
	}
	view.Scroll(ui.Point{X: 85, Y: 175}, 0, 540)
	if err := view.Click(n.text("about_settings")); err != nil || n.settingsSection != "about" {
		t.Fatalf("bottom rail item remained unreachable in a short window: %v", err)
	}
}

func TestNativeClipboardSettingsKeepSequentialControlsTogether(t *testing.T) {
	t.Setenv("XDG_SESSION_TYPE", "x11")
	t.Setenv("WAYLAND_DISPLAY", "")
	t.Setenv("WAYLAND_SOCKET", "")
	n := &nativeMain{showSettings: true, settingsSection: "clipboard", preferences: map[string]string{"app.language": "en"}}
	view := ui.NewTester(n.windowContent(), 670, 760)
	shortcut := n.text("sequential_paste_hotkey_label")
	clear := n.text("sequential_paste_clear_queue")
	if view.HasText(shortcut) || view.HasText(clear) {
		t.Fatal("disabled sequential paste showed its shortcut or queue controls")
	}
	n.preferences["app.sequential_mode"] = "true"
	n.history.Reset(protocol.RuntimeState{ServiceInstanceId: "fixture", PrivacyEpoch: 1}, history.Filter{})
	n.queueCount.Bind(n.history.State())
	n.queueCount.FinishRead(n.queueCount.BeginRead(), protocol.QueueStatus{Revision: "empty"}, nil)
	n.syncSettingsView()
	view.Frame()
	if !view.HasText(shortcut) || view.HasText(clear) {
		t.Fatal("empty sequential queue should show only the shortcut")
	}
	n.queueCount.FinishRead(n.queueCount.BeginRead(), protocol.QueueStatus{Count: 3, Revision: "three"}, nil)
	n.syncSettingsView()
	view.Frame()
	order := []string{n.text("search_hotkey_label"), "Move pasted entries to top", n.text("paste_method"),
		n.text("sequential_paste_mode"), clear, shortcut, n.text("global_hotkey")}
	lastY := float32(-1)
	for _, label := range order {
		bounds, shown := view.Find(label)
		if !shown || bounds.Y <= lastY {
			t.Fatalf("%q missing or out of order: %v shown=%t", label, bounds, shown)
		}
		lastY = bounds.Y
	}
	if runtime.GOOS == "linux" {
		t.Setenv("XDG_SESSION_TYPE", "wayland")
		state := n.history.State()
		n = &nativeMain{showSettings: true, settingsSection: "clipboard", preferences: n.preferences}
		n.history.Reset(state, history.Filter{})
		n.queueCount.Bind(state)
		n.queueCount.FinishRead(n.queueCount.BeginRead(), protocol.QueueStatus{Count: 3, Revision: "three"}, nil)
		view = ui.NewTester(n.windowContent(), 670, 760)
		if !view.HasText(n.text("wayland_manual_paste_hint")) || view.HasText(shortcut) ||
			!view.HasText(n.text("paste_method")) || !view.HasText(n.text("sequential_paste_mode")) || !view.HasText(clear) {
			t.Fatal("Wayland did not limit the available controls to its own queue features")
		}
		if !view.HasText("Bind dezirclip-mygo --paste-next in your desktop’s custom shortcuts to paste the next text item.") {
			t.Fatal("Wayland without a portal did not explain the system shortcut command")
		}
		const systemShortcuts = "In your desktop’s custom shortcuts, bind dezirclip-mygo --show to open clipboard history or dezirclip-mygo --search to focus search."
		if !view.HasText(systemShortcuts) || view.HasText(n.text("global_hotkey")) || view.HasText(n.text("search_hotkey_label")) {
			t.Fatal("Wayland without a portal did not replace the unavailable shortcut recorders")
		}
		n.settingsSection = "tools"
		n.screenshotCapability = nativeScreenshotAvailable
		n.syncNativeView()
		view.Frame()
		const quickLauncher = "Bind dezirclip-mygo --quick-paste in your desktop’s custom shortcuts to open Quick Paste."
		const screenshotLaunchers = "Bind dezirclip-mygo --screenshot and dezirclip-mygo --screenshot-region in your desktop’s custom shortcuts for full-screen and region capture."
		if !view.HasText(quickLauncher) || view.HasText(n.text("quick_paste_hotkey_label")) {
			t.Fatal("Wayland without a portal did not expose the Quick Paste launcher")
		}
		if !view.HasText(screenshotLaunchers) || view.HasText(n.text("screenshot_hotkey")) {
			t.Fatal("Wayland without a shortcut portal did not expose the screenshot launchers")
		}
		n.waylandPlatform = new(application.PlatformReport)
		if err := json.Unmarshal([]byte(`{
			"native_wayland": true,
			"read": {"availability": {"status": "unsupported", "reason": "extension_unavailable"}},
			"write": {"availability": {"status": "unsupported", "reason": "extension_unavailable"}},
			"auto_paste": {"availability": {"status": "unsupported", "reason": "adapter_unavailable"}},
			"resolve_source": {"availability": {"status": "unsupported", "reason": "protocol_limit"}},
			"wayland": {
				"failure": "data_control_unavailable",
				"portals": [{"interface": "org.freedesktop.portal.GlobalShortcuts", "status": "interface_present"}]
			},
			"window_interactions": {"screenshot_requestable": true}
		}`), n.waylandPlatform); err != nil {
			t.Fatal(err)
		}
		n.syncNativeView()
		view.Frame()
		if view.HasText(quickLauncher) || !view.HasText(n.text("quick_paste_hotkey_label")) {
			t.Fatal("Wayland with a portal did not restore the Quick Paste recorder")
		}
		if view.HasText(screenshotLaunchers) || !view.HasText(n.text("screenshot_hotkey")) {
			t.Fatal("Wayland with a shortcut portal did not restore the screenshot recorder")
		}
		n.settingsSection = "clipboard"
		n.syncNativeView()
		view.Frame()
		if view.HasText(systemShortcuts) || !view.HasText(n.text("global_hotkey")) || !view.HasText(n.text("search_hotkey_label")) || !view.HasText(shortcut) {
			t.Fatal("Wayland with a portal did not restore the clipboard shortcut recorders")
		}
		about := &nativeMain{
			showSettings: true, settingsSection: "about", buildDetailsOpen: true,
			preferences: n.preferences, waylandPlatform: n.waylandPlatform,
		}
		details := ui.NewTester(about.windowContent(), 670, 760)
		details.Frame()
		for _, text := range []string{
			"Copy and save from the focused window",
			"The desktop does not provide the Data Control extension.",
			"Data Control does not identify the application that set the clipboard.",
			"DezirClip has not integrated RemoteDesktop input. Automatic paste can still work in editors with accessibility support.",
			n.text("wayland_portal_scope"),
		} {
			if !details.HasText(text) {
				t.Fatalf("Wayland build details omitted %q", text)
			}
		}
		about.clipboardMonitoring = true
		about.syncNativeView()
		details.Frame()
		if !details.HasText(n.text("wayland_gnome_capture")) || details.HasText(n.text("wayland_data_control_missing")) {
			t.Fatal("GNOME capture must update without reopening settings")
		}
		about.clipboardMonitoring = false
		about.syncNativeView()
		details.Frame()
		if details.HasText(n.text("wayland_gnome_capture")) || !details.HasText(n.text("wayland_data_control_missing")) {
			t.Fatal("disabling the GNOME extension must restore the foreground-only hint")
		}
		n.settingsSection = "tools"
		for _, row := range []struct{ reason, hint string }{
			{"extension_unavailable", "wayland_screenshot_unavailable"},
			{"adapter_unavailable", "wayland_screenshot_adapter_unavailable"},
		} {
			report := *n.waylandPlatform
			report.WindowInteractions.ScreenshotRequestable = false
			report.WindowInteractions.Screenshot.Availability.Reason = row.reason
			n.waylandPlatform, about.waylandPlatform = &report, &report
			n.syncNativeView()
			about.syncNativeView()
			view.Frame()
			details.Frame()
			if !view.HasText(n.text(row.hint)) || !details.HasText(n.text(row.hint)) || view.HasText(n.text("capture_now")) {
				t.Fatalf("Screenshot tools and build details did not explain %s", row.reason)
			}
		}
		report := *n.waylandPlatform
		report.WindowInteractions.ScreenshotRequestable = true
		n.waylandPlatform = &report
		n.screenshotCapability = nativeScreenshotUnavailable
		n.syncNativeView()
		view.Frame()
		if !view.HasText(n.text("wayland_screenshot_delivery_unavailable")) || view.HasText(n.text("capture_now")) {
			t.Fatal("A requestable portal without a delivery path must explain why capture is unavailable")
		}
	}
}

func TestNativeResponsiveSettingsFieldPlacement(t *testing.T) {
	t.Setenv("XDG_SESSION_TYPE", "x11")
	t.Setenv("WAYLAND_DISPLAY", "")
	t.Setenv("WAYLAND_SOCKET", "")
	t.Setenv("DEZIRCLIP_DISABLE_LINUX_SERVICES", "")
	n := nativeMain{showSettings: true, settingsSection: "general", preferences: map[string]string{"app.language": "en"}}
	view := ui.NewTester(n.windowContent(), 699, 420)
	for _, test := range []struct{ width, columns int }{{699, 1}, {700, 2}, {999, 2}, {1000, 3}} {
		view.Resize(float32(test.width), 420)
		first, firstOK := view.Find(n.text("autostart"))
		second, secondOK := view.Find(n.text("hide_tray_icon"))
		third, thirdOK := view.Find(n.text("edge_docking"))
		if !firstOK || !secondOK || !thirdOK {
			t.Fatalf("settings controls missing at width %d: %v", test.width, view.Texts())
		}
		sameRow := func(y float32) bool { return y >= first.Y-2 && y <= first.Y+2 }
		if (second.X > first.X) != (test.columns >= 2) || (third.X > second.X) != (test.columns == 3) ||
			sameRow(second.Y) != (test.columns >= 2) || sameRow(third.Y) != (test.columns == 3) {
			t.Fatalf("width %d: expected %d columns, got bounds %v, %v, %v", test.width, test.columns, first, second, third)
		}
	}
}

func TestNativeCompactChromeAndEmojiGrid(t *testing.T) {
	n := nativeMain{preferences: map[string]string{"app.language": "en"}}
	setHistoryRows(&n.history, []protocol.DesktopEntry{{Id: 1, Preview: "Short history fixture", SourceApp: "Example Editor", ContentType: "text", Tags: []string{}}})
	view := ui.NewTester(n.windowContent(), 360, 420)
	if !view.HasText("EXAMPLE EDITOR") && !view.HasText("Example Editor") {
		t.Fatal("detailed history is missing source metadata")
	}
	n.openSettings()
	n.syncNativeView()
	view.Frame()
	n.applySavedSetting("app.compact_mode", "true")
	view.Frame()
	if n.shownHistoryLayout == n.historyLayoutRevision {
		t.Fatal("the history transition started when Settings still covered the list")
	}
	n.closeSettings()
	n.syncNativeView()
	view.Frame()
	if n.shownHistoryLayout != n.historyLayoutRevision {
		t.Fatal("the history transition did not start after closing Settings")
	}
	if view.HasText("EXAMPLE EDITOR") || view.HasText("Example Editor") || !view.HasText("Short history fixture") {
		t.Fatal("compact mode did not replace detailed metadata")
	}
	n.showEmoji = true
	n.syncNativeView()
	for _, width := range []int{360, 780} {
		view.Resize(float32(width), 420)
		view.Advance(2 * nativeAppearanceMotion)
		emoji := emojiCatalog().Emoji[0].Entries
		first, ok := view.Find(emoji[0].Value)
		second, ok2 := view.Find(emoji[1].Value)
		if !ok || !ok2 || first.X > 18 || second.X <= first.X || second.Y != first.Y || second.X+second.W >= float32(width) {
			t.Fatalf("emoji grid is offset or overflowing at width %d: %+v %+v", width, first, second)
		}
	}
}

func TestNativeHistoryRendersCachedRichTextOnlyForVisibleContent(t *testing.T) {
	window := nativeMain{preferences: map[string]string{"app.language": "en"}}
	const richText = "<p><strong>Rich clipboard sample</strong></p><p>Details from the original entry</p>"
	row := protocol.DesktopEntry{Id: 1, Timestamp: 1, ContentType: "rich_text", SourceApp: "Editor",
		Preview: "Short clipboard summary", Tags: []string{}}
	setHistoryRows(&window.history, []protocol.DesktopEntry{row})
	key := window.cardKey(row)
	window.cardMedia.Complete(window.cardMedia.Begin(t.Context(), key), nativeCardMedia{rich: patterns.ParseItemCardRichText(richText)})
	view := ui.NewTester(window.windowContent(), 400, 350)
	if !view.HasText("Details from the original entry") {
		t.Fatalf("card did not draw its cached formatting: %v", view.Texts())
	}
	setHistoryRowTags(&window.history, 0, nil)
	window.syncHistoryRow(window.history.IDAt(0))
	view.Frame()
	hiddenLabel := nativeCardSummary(window.history.Row(0), window.language())
	if view.HasText("Details from the original entry") || !view.HasText(hiddenLabel) {
		t.Fatalf("card exposed rich content after concealment: %v", view.Texts())
	}
	authorized := row
	markup := "<p>Details from the authorized reveal</p>"
	authorized.HtmlContent = &markup
	setHistoryInstance(&window.history, "reveal-fixture")
	seedProtectedBody(t, &window, authorized, newProtectedBody(authorized, window.language()))
	window.syncNativeView()
	window.syncHistoryRow(window.history.IDAt(0))
	view.Frame()
	if !view.HasText("Details from the authorized reveal") || view.HasText("Details from the original entry") {
		t.Fatalf("revealed card did not use its authorized body: %v", view.Texts())
	}
	if !window.clearProtectedRows() {
		t.Fatal("focus loss did not retire the authorized reveal")
	}
	view.Frame()
	if view.HasText("Details from the authorized reveal") || !view.HasText(hiddenLabel) {
		t.Fatal("card retained revealed content after focus loss cleared protected rows")
	}
	window.session = t.Context()
	window.rowAction(window.history.Row(0), window.history.Generation(), history.Copy)
	view.Frame()
	if !view.HasText("Reveal the sensitive entry first") {
		t.Fatal("the concealed entry's copy denial was not published to the retained view")
	}
}

func TestNativeEmojiAutomaticallyReachesFinalChoices(t *testing.T) {
	window := nativeMain{showEmoji: true, preferences: map[string]string{"app.language": "en"}}
	view := ui.NewTester(window.windowContent(), 360, 330)
	groups := window.emojiPanel().results["emoji"].matches
	lastGroup := groups[len(groups)-1]
	symbol := lastGroup.choices[len(lastGroup.choices)-1].Value
	if view.HasText(symbol) {
		t.Fatal("initial viewport rendered the last emoji")
	}
	for attempt := 0; attempt < 12; attempt++ {
		view.Scroll(ui.Point{X: 180, Y: 235}, 0, 3200)
		bounds, rendered := view.Find(symbol)
		if rendered && bounds.Y >= 0 && bounds.Y+bounds.H <= 330 {
			return
		}
	}
	t.Fatalf("scrolling alone did not reach the last emoji %q", symbol)
}

func TestNativeMonospaceFollowsRecipeAndHostChoice(t *testing.T) {
	n := nativeMain{theme: "macos", mode: "light", preferences: map[string]string{}}
	if font := n.mainMonospaceFont(); font != "SF Mono, Cascadia Code, JetBrains Mono, Noto Sans Mono, Consolas, monospace" {
		t.Fatalf("FlatWhite monospace font: %q", font)
	}
	n.preferences[protocol.SettingFontMono] = " Example Mono "
	if font := n.mainMonospaceFont(); font != "Example Mono" {
		t.Fatalf("host monospace font: %q", font)
	}
	delete(n.preferences, protocol.SettingFontMono)
	n.mode = "dark"
	n.theme = "scifi"
	n.configureThemes(n.theme, "", "")
	if font := n.mainMonospaceFont(); font != "JetBrains Mono, Cascadia Code, Noto Sans Mono, Consolas, monospace" {
		t.Fatalf("Sci-Fi monospace font: %q", font)
	}
	n.importedTheme = &nativeTheme{base: "macos"}
	if font := n.mainMonospaceFont(); font != "" {
		t.Fatalf("compiled monospace leaked into an imported theme: %q", font)
	}
}

func TestNativeEmojiSwitchKeepsPanelAndHistory(t *testing.T) {
	n := nativeMain{showEmoji: true, preferences: map[string]string{
		"app.language": "en", "app.emoji_panel_enabled": "true",
	}}
	setHistoryInstance(&n.history, "fixture")
	setHistoryRows(&n.history, []protocol.DesktopEntry{{Id: 11}})
	n.history.SelectIndex(0)
	generation := n.history.Generation()
	panel := n.emojiPanel()
	scope := n.emojiFavoriteScope()
	read, ok := panel.favoriteModel.BeginRead(scope)
	if !ok || !panel.favoriteModel.FinishRead(read, scope, nil, "", nil) {
		t.Fatal("could not load fixture favorites")
	}
	view := ui.NewTester(n.windowContent(), 430, 420)
	emoji := panel.results["emoji"]
	if _, ok := n.builtinRecipeKit(); !ok {
		t.Fatal("the embedded Mica recipe was unavailable")
	}
	if panel.visibleTab != "emoji" || emoji == nil || len(emoji.matches) == 0 {
		t.Fatal("emoji did not populate its initial pane")
	}
	// The prior result stays mounted while the first load of the other
	// catalog is outstanding.
	panel.searching = true
	n.applySavedSetting(nativeEmojiTabSetting, "symbols")
	view.Frame()
	if panel.visibleTab != "emoji" || panel.results["emoji"] != emoji ||
		view.HasText(n.text("common_loading")) {
		t.Fatal("a pending tab switch replaced the visible character list")
	}
	panel.searching = false
	n.refreshEmojiPanel()
	view.Frame()
	symbols := panel.results["symbols"]
	if panel.visibleTab != "symbols" || symbols == nil || len(symbols.matches) == 0 {
		t.Fatal("symbols did not appear after changing tabs")
	}
	n.applySavedSetting(nativeEmojiTabSetting, "favorites")
	view.Frame()
	if !view.HasText(n.text("emoji_add_files")) {
		t.Fatalf("favorites control missing: %v", view.Texts())
	}
	panel.searching = true
	panel.query = "heart"
	n.applySavedSetting(nativeEmojiTabSetting, "emoji")
	view.Frame()
	if panel.visibleTab != "favorites" || !view.HasText(n.text("emoji_add_files")) || view.HasText(n.text("emoji_search")) {
		t.Fatal("the favorites layout changed while the character results were still loading")
	}
	panel.searching = false
	panel.query = ""
	n.refreshEmojiPanel()
	view.Frame()
	if n.emoji != panel || !panel.favoriteModel.Ready() || panel.visibleTab != "emoji" || panel.results["emoji"] != emoji || !n.showEmoji || n.history.Generation() != generation ||
		n.history.SelectedID() != 11 {
		t.Fatalf("tab switch changed presentation: panel=%v favorites=%v tab=%q catalog=%v shown=%v history=%d/%d selected=%d",
			n.emoji == panel, panel.favoriteModel.Ready(), panel.visibleTab, panel.results["emoji"] == emoji,
			n.showEmoji, n.history.Generation(), generation, n.history.SelectedID())
	}
}

func TestNativeEmojiTabTransitionKeepsWindowHeaderStill(t *testing.T) {
	n := nativeMain{showEmoji: true}
	n.configured(map[string]string{"app.theme": "macos", "app.color_mode": "light", "app.language": "en", "app.emoji_panel_enabled": "true"})
	view := ui.NewTester(n.windowContent(), 430, 420)
	view.Advance(2 * nativeAppearanceMotion)
	header, ok := view.Find(n.text("emoji_tab"))
	if !ok || header.Y+header.H < 12 || header.Y+header.H >= 60 {
		t.Fatalf("could not locate the window title: %+v", header)
	}
	initial := view.Image()
	headerEnd := initial.PixOffset(0, int(header.Y+header.H))
	initialHeader := bytes.Clone(initial.Pix[:headerEnd])
	n.applySavedSetting(nativeEmojiTabSetting, "symbols")
	view.Frame()
	start := view.Image()
	contentStart := start.PixOffset(0, 160)
	transitioning := bytes.Clone(start.Pix[contentStart:])
	if !bytes.Equal(start.Pix[:headerEnd], initialHeader) {
		t.Fatal("switching emoji tabs repainted the window header differently")
	}
	view.Advance(2 * nativeAppearanceMotion)
	settled := view.Image()
	if bytes.Equal(settled.Pix[contentStart:], transitioning) {
		t.Fatal("the character results switched without a local transition")
	}
	if !bytes.Equal(settled.Pix[:headerEnd], initialHeader) {
		t.Fatal("the tab transition changed the window header")
	}
}

func TestNativeSettingChangesRetainFocusAndAnimateDependentRows(t *testing.T) {
	n := nativeMain{showSettings: true, settingsSection: "general", login: nativeLoginState{known: true}}
	n.configured(map[string]string{
		"app.theme": "macos", "app.color_mode": "light", "app.language": "en",
		"app.idle_destroy_enabled": "true", "app.idle_destroy_seconds": "73",
	})
	view := ui.NewTester(n.windowContent(), 1020, 580)
	view.Advance(2 * nativeAppearanceMotion)
	label := n.text("idle_destroy_seconds")
	if err := view.Click(n.settingsHelpLabel(label)); err != nil {
		t.Fatal(err)
	}
	view.Key(0, ui.KeyTab)
	if active, _ := view.TextInputActive(); !active {
		t.Fatal("the delay field did not take keyboard focus")
	}
	n.applySavedSetting("app.hide_tray_icon", "true")
	n.syncNativeView()
	view.Frame()
	if active, _ := view.TextInputActive(); !active || n.appearanceRevision != 0 || !n.appearanceMotionUntil.IsZero() {
		t.Fatal("an unrelated toggle changed the active field or scheduled a window transition")
	}
	n.applySavedSetting("app.sound_enabled", "true")
	n.syncNativeView()
	view.Frame()
	if active, _ := view.TextInputActive(); !active || !view.FrameRequested() {
		t.Fatal("expanding the sound options should preserve focus and schedule a local transition")
	}
	view.Advance(2 * nativeAppearanceMotion)
	if !view.HasText(n.text("sound_volume")) {
		t.Fatal("the sound volume field did not settle into the general settings")
	}
}

func TestNativeWideTagLibraryKeepsNavigationBesideHistory(t *testing.T) {
	n := nativeMain{tagLibrary: &nativeTagLibrary{Navigation: taglibrary.Navigation{Sort: "time"}}, preferences: map[string]string{"app.language": "en"}}
	seedTagCatalog(t, &n.tagCatalog, map[string]uint64{"Work": 3})
	view := ui.NewTester(n.windowContent(), 740, 360)
	if err := view.Click("Work"); err != nil || n.tagLibrary.Selected != "Work" {
		t.Fatalf("wide tag navigation did not select the tag: %v", err)
	}
	setHistoryRows(&n.history, []protocol.DesktopEntry{{Id: 1, Preview: "Tagged entry fixture", ContentType: "text", Tags: []string{"Work"}}})
	n.syncHistoryView()
	view.Frame()
	rail, ok := view.Find("Work")
	entry, ok2 := view.Find("Tagged entry fixture")
	if !ok || !ok2 || rail.X+rail.W >= entry.X || entry.Y >= 360 {
		t.Fatalf("tag navigation and entry bounds: %+v %+v, visible texts %v", rail, entry, view.Texts())
	}
	if err := view.Click(n.text("tag_collapse_navigation")); err != nil || !n.tagLibrary.railCollapsed {
		t.Fatalf("the tag rail did not collapse: %v", err)
	}
	if err := view.Click(n.text("tag_search_label")); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	view.Type("tag:work")
	if n.tagLibrary.railCollapsed || n.tagLibrary.nameQuery != "tag:work" {
		t.Fatalf("rail collapsed=%t, search query=%q, visible labels %v", n.tagLibrary.railCollapsed, n.tagLibrary.nameQuery, view.Texts())
	}
	view.Resize(360, 420)
	if _, ok := view.Find(n.text("tags") + ": Work"); !ok || n.tagLibrary.Selected != "Work" {
		t.Fatal("switching to the narrow tag picker lost the current tag")
	}
}

func TestNativeTagLibrarySelectsFirstCatalogChoiceOnEntry(t *testing.T) {
	tags := &nativeTagLibrary{Navigation: taglibrary.Navigation{SelectInitial: true}}
	n := nativeMain{tagLibrary: tags}
	if n.selectInitialTag() || tags.Selected != "" {
		t.Fatal("the initial choice used an unconfirmed catalog")
	}
	seedTagCatalog(t, &n.tagCatalog, map[string]uint64{"Personal": 1, "Work": 1})
	if !n.selectInitialTag() || tags.Selected != "Personal" {
		t.Fatal("entering the library did not select its first tag")
	}
	tags.Selected = "Work"
	if n.selectInitialTag() || tags.Selected != "Work" {
		t.Fatal("a catalog refresh replaced the user's choice")
	}
	n.tagLibrary = &nativeTagLibrary{Navigation: taglibrary.Navigation{Selected: "Work", SelectInitial: true}}
	if n.selectInitialTag() || n.tagLibrary.Selected != "Work" {
		t.Fatal("the initial choice replaced a selection made while loading")
	}
}

func TestNativeNarrowTagPickerClick(t *testing.T) {
	n := nativeMain{tagLibrary: &nativeTagLibrary{Navigation: taglibrary.Navigation{Sort: "time", Selected: "goal"}}, preferences: map[string]string{"app.language": "en"}}
	seedTagCatalog(t, &n.tagCatalog, map[string]uint64{"goal": 1, "sensitive": 160, "密码": 0})
	view := ui.NewTester(n.windowContent(), 430, 650)
	for _, name := range []string{"sensitive", "密码", "goal"} {
		if err := view.Click(n.text("tags") + ": " + n.tagLibrary.Selected); err != nil {
			t.Fatal(err)
		}
		if !view.Focused(n.text("tag_search_label")) {
			t.Fatal("picker not open")
		}
		row, ok := view.Find(name)
		if !ok {
			t.Fatalf("missing option %q: %v", name, view.Texts())
		}
		view.MoveTo(row.Center())
		view.ClickAt(row.Center())
		view.Frame()
		if n.tagLibrary.Selected != name || view.Focused(n.text("tag_search_label")) {
			t.Fatalf("clicking %q at %v selected %q, visible %v", name, row, n.tagLibrary.Selected, view.Texts())
		}
	}
}

func TestNativeNarrowTagPickerFiltersChoices(t *testing.T) {
	n := nativeMain{tagLibrary: &nativeTagLibrary{Navigation: taglibrary.Navigation{Sort: "time"}}, preferences: map[string]string{"app.language": "en"}}
	seedTagCatalog(t, &n.tagCatalog, map[string]uint64{"Personal": 1, "Work": 3})
	view := ui.NewTester(n.windowContent(), 360, 420)
	if err := view.Click(n.text("tags") + ": " + n.text("tags")); err != nil {
		t.Fatal(err)
	}
	if !view.Focused(n.text("tag_search_label")) {
		t.Fatal("the picker did not focus its search field")
	}
	view.Type("tag:wor")
	if _, ok := view.Find("Personal"); ok {
		t.Fatal("unrelated tag stayed visible after typing")
	}
	if _, ok := view.Find("Work"); !ok {
		t.Fatal("the filtered tag was not offered")
	}
	if !view.Focused(n.text("tag_search_label")) {
		t.Fatalf("filtering did not retain input focus: %v", view.Texts())
	}
	view.Key(0, ui.KeyEnter)
	if n.tagLibrary.Selected != "Work" {
		t.Fatalf("Enter chose %q, want Work, visible texts %v", n.tagLibrary.Selected, view.Texts())
	}
	n.tagLibrary.Query = "fixture"
	n.syncNativeView()
	view.Frame()
	if err := view.Click(n.text("tag_clear_search")); err != nil || n.tagLibrary.Query != "" {
		t.Fatalf("the clear button did not clear the tagged-entry search: %v", err)
	}
}

func TestNativeTagActionAvailabilityFollowsTheSelectedTag(t *testing.T) {
	n := nativeMain{tagLibrary: &nativeTagLibrary{Navigation: taglibrary.Navigation{Sort: "time"}}, preferences: map[string]string{"app.language": "en"}}
	seedTagCatalog(t, &n.tagCatalog, map[string]uint64{"Work": 1})
	view := ui.NewTester(n.windowContent(), 740, 360)
	actions := n.text("tag_actions")
	click := func(label string) {
		t.Helper()
		if err := view.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	click(actions)
	if n.menu.Active() {
		t.Fatal("tag actions were enabled without a selected tag")
	}
	click("Work")
	click(actions)
	if !n.menu.Active() {
		t.Fatal("selected tag did not enable its action menu")
	}
	click(n.text("sort_usage"))
	if n.menu.Active() || n.tagLibrary.Sort != "count" {
		t.Fatal("sort action did not update the selected tag and close the menu")
	}
	click(n.text("tag_manage"))
	click(actions)
	if !n.tagLibrary.batch.model.Enabled() || n.menu.Active() {
		t.Fatal("tag actions should be disabled during batch selection")
	}
}

func TestNativeTagBatchPreservesVisiblePreviews(t *testing.T) {
	n := nativeMain{tagLibrary: &nativeTagLibrary{Navigation: taglibrary.Navigation{Selected: "Work", Sort: "time"}}, preferences: map[string]string{"app.language": "en"}}
	seedTagCatalog(t, &n.tagCatalog, map[string]uint64{"Work": 1})
	setHistoryRows(&n.history, []protocol.DesktopEntry{
		{Id: 1, Timestamp: 1, ContentType: "files", Preview: "Example attachment", Tags: []string{"Work"}},
	})
	bitmap := ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 160, 96)))
	load := n.cardMedia.Begin(t.Context(), n.cardKey(n.history.Row(0)))
	n.cardMedia.Complete(load, nativeCardMedia{attachments: []patterns.PreviewAttachment{
		{Name: "Picture.png", Bitmap: bitmap}, {Name: "Notes.pdf"},
	}})
	for _, width := range []int{360, 740} {
		t.Run(strconv.Itoa(width), func(t *testing.T) {
			n.tagLibrary.batch.model.SetEnabled(false, n.history.Generation())
			setHistoryRowTags(&n.history, 0, []string{"Work"})
			view := ui.NewTester(n.windowContent(), float32(width), 400)
			if err := view.Click(n.text("tag_manage")); err != nil || !n.tagLibrary.batch.model.Enabled() {
				t.Fatalf("could not enter batch selection: %v", err)
			}
			if _, visible := view.Find("Picture.png"); !visible {
				t.Fatal("entering batch selection dropped the attachment preview")
			}
			setHistoryRowTags(&n.history, 0, nil)
			n.syncHistoryRow(n.history.IDAt(0))
			view.Frame()
			if _, visible := view.Find("Picture.png"); visible {
				t.Fatal("batch selection exposed a concealed attachment")
			}
		})
	}
}

func TestNativeTagRevealRejectsRetiredPageOrSession(t *testing.T) {
	tags := &nativeTagLibrary{Navigation: taglibrary.Navigation{Selected: "Work"}}
	session, cancel := context.WithCancel(t.Context())
	defer cancel()
	n := nativeMain{tagLibrary: tags, session: session}
	n.history.Reset(protocol.RuntimeState{ServiceInstanceId: "reveal-fixture"}, n.historyFilter())
	setHistoryRows(&n.history, []protocol.DesktopEntry{{Id: 1, Tags: []string{"Work", "sensitive"}}})
	retired := *tags
	n.setTagDisclosure(&retired, true)
	if n.disclosure.HasBatch() {
		t.Fatal("a previous tag page could reveal the new page")
	}
	cancel()
	n.setTagDisclosure(tags, true)
	if n.disclosure.HasBatch() {
		t.Fatal("a cancelled session could start a batch reveal")
	}
}

func TestNativeTagBatchAndBulkRevealAreIndependent(t *testing.T) {
	for _, revealFirst := range []bool{false, true} {
		t.Run("revealFirst="+strconv.FormatBool(revealFirst), func(t *testing.T) {
			tags := &nativeTagLibrary{Navigation: taglibrary.Navigation{Selected: "Work", Sort: "time"}}
			n := nativeMain{tagLibrary: tags, session: context.Background(), preferences: map[string]string{"app.language": "en"}}
			seedTagCatalog(t, &n.tagCatalog, map[string]uint64{"Work": 1})
			n.cardTagColors = map[string]string{}
			n.history.Reset(protocol.RuntimeState{ServiceInstanceId: "reveal-fixture"}, n.historyFilter())
			setHistoryRows(&n.history, historyFixtureRows(&n.history), 1)
			setHistoryRows(&n.history, []protocol.DesktopEntry{
				{Id: 7, Timestamp: 10, ContentType: "text", Preview: "••••••", Tags: []string{"Work", "sensitive"}},
			})
			view := ui.NewTester(n.windowContent(), 740, 400)
			click := func(key string) {
				t.Helper()
				if err := view.Click(n.text(key)); err != nil {
					t.Fatal(err)
				}
			}
			if revealFirst {
				click("tag_reveal_all")
				click("tag_manage")
			} else {
				click("tag_manage")
				click("tag_reveal_all")
			}
			if !tags.batch.model.Enabled() || !n.disclosure.HasBatch() {
				t.Fatal("batch selection and bulk reveal did not stay active together")
			}
			// Supply the body that an authorized reveal read would return.
			seedProtectedBody(t, &n, n.history.Row(0), &nativeProtectedBody{summary: "Revealed Work entry"})
			n.syncHistoryRow(n.history.IDAt(0))
			view.Frame()
			if _, ok := view.Find("Revealed Work entry"); !ok {
				t.Fatal("bulk-revealed content was hidden in batch mode")
			}
			click("tag_select_all")
			click("tag_hide_all")
			if !tags.batch.model.Enabled() || !tags.batch.model.Includes(7) || n.disclosure.HasBatch() {
				t.Fatal("hiding protected content changed the batch selection")
			}
			if _, ok := view.Find("Revealed Work entry"); ok {
				t.Fatal("protected content stayed visible after hiding it")
			}
			click("tag_reveal_all")
			if !n.clearProtectedRows() {
				t.Fatal("focus loss did not end bulk reveal mode")
			}
			view.Frame()
			if _, ok := view.Find(n.text("tag_reveal_all")); !ok || !tags.batch.model.Includes(7) {
				t.Fatal("focus loss did not refresh the reveal action while preserving selection")
			}
		})
	}
}

func TestNativeMainUsesSavedInterfaceFont(t *testing.T) {
	window := nativeMain{theme: "macos", mode: "dark", preferences: map[string]string{"app.font_main": " Custom UI "}}
	font := func() string {
		var active string
		ui.NewTester(func() {
			c := ui.Current()
			window.applyWindowTheme(c, window.preset().Tokens())
			active = c.Theme().Font
		}, 360, 400)
		return active
	}
	if configured := font(); configured != "Custom UI" || window.previewAppearance().theme().Font != configured {
		t.Fatal("main and preview did not use the saved interface font")
	}
	delete(window.preferences, "app.font_main")
	if fallback := font(); fallback != "SF Pro Text" || window.previewAppearance().theme().Font != fallback {
		t.Fatal("main and preview did not restore the selected theme font")
	}
}

func TestGlassOpacityBudget(t *testing.T) {
	prev := desktopGlassLayers(0)
	for p := 0; p <= 100; p++ {
		v := desktopGlassLayers(p)
		alpha := v.tint + (1-v.tint)*float32(v.card)/100
		if diff := alpha - float32(p)/100; diff < -0.006 || diff > 0.006 || v.tint < prev.tint || v.card < prev.card || v.blur < prev.blur || v.blur > 40 {
			t.Fatalf("opacity %d: layers %+v, combined alpha %.3f", p, v, alpha)
		}
		prev = v
	}
}

func TestWindowsGlassPanelFollowsSlider(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Windows host backdrop")
	}
	for _, mode := range []string{"light", "dark"} {
		n := nativeMain{theme: "liquid-glass", mode: mode, windows11: true, preferences: map[string]string{"app.language": "en"}}
		n.configureThemes(n.theme, "", "")
		tester := ui.NewTester(n.windowContent(), 360, 400)
		for _, p := range []int{0, 10, 21, 35, 50, 65, 85, 100, 21, 0} {
			n.surfaceOpacityDraft = &p
			n.syncNativeView()
			tester.Frame()
			tester.Advance(nativeAppearanceMotion)
			got := int(tester.Image().RGBAAt(340, 380).A)
			want := (p*255 + 50) / 100
			if got < want-14 || got > want+14 || (p == 0 || p == 100) && got != want {
				t.Fatalf("%s %d%%: panel alpha %d, expected near %d", mode, p, got, want)
			}
		}
	}
}

func TestNativeWindowsBackdropTint(t *testing.T) {
	for _, preset := range []struct {
		theme string
		alpha uint8
	}{
		{"mica", 108},
		{"acrylic", 70},
	} {
		t.Run(preset.theme, func(t *testing.T) {
			n := nativeMain{theme: preset.theme, mode: "dark", windows11: true, preferences: map[string]string{
				"app.language": "en", "app.surface_opacity": "65", "app.custom_background_opacity": "0", backgroundSetting: "fixture.png",
			}}
			setHistoryInstance(&n.history, "test-host")
			view := ui.NewTester(n.windowContent(), 360, 400)
			sample := func() uint8 { return view.Image().RGBAAt(340, 380).A }
			if got := sample(); got != preset.alpha {
				t.Fatalf("system material tint at 65%% = %d, want %d", got, preset.alpha)
			}
			n.background = nativeBackground{
				key:    n.backgroundKey(n.history.State()),
				bitmap: ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 2, 2))),
			}
			n.syncNativeView()
			view.Advance(nativeAppearanceMotion)
			if got := sample(); got != 166 {
				t.Fatalf("custom background tint at 65%% = %d, want 166", got)
			}
			n.background = nativeBackground{}
			for _, percent := range []int{0, 100} {
				n.preferences["app.surface_opacity"] = strconv.Itoa(percent)
				n.syncNativeView()
				view.Advance(nativeAppearanceMotion)
				if got, want := sample(), uint8(percent*255/100); got != want {
					t.Fatalf("tint at %d%% = %d, want %d", percent, got, want)
				}
			}
		})
	}
}

func TestNativeMainShellOpacity(t *testing.T) {
	t.Setenv("XDG_SESSION_TYPE", "x11")
	t.Setenv("WAYLAND_DISPLAY", "")
	t.Setenv("WAYLAND_SOCKET", "")
	for _, name := range []string{"retro", "mica", "acrylic", "liquid-glass", "macos", "scifi"} {
		customizable := name == "mica" || name == "acrylic" || name == "liquid-glass"
		for _, mode := range []string{"light", "dark"} {
			t.Run(name+"/"+mode, func(t *testing.T) {
				window := nativeMain{theme: name, mode: mode, preferences: map[string]string{"app.language": "en"}}
				window.configureThemes(name, "", "")
				tester := ui.NewTester(window.windowContent(), 360, 400)
				for _, percent := range []int{0, 20, 65, 85, 100} {
					window.preferences["app.surface_opacity"] = strconv.Itoa(percent)
					window.syncNativeView()
					tester.Frame()
					tester.Advance(nativeAppearanceMotion)
					want := 255
					if customizable {
						want = (percent*255 + 50) / 100
					}
					if name == "liquid-glass" {
						light := map[int]int{0: 0, 20: 95, 65: 228, 85: 252, 100: 255}
						dark := map[int]int{0: 0, 20: 100, 65: 235, 85: 255, 100: 255}
						want = light[percent]
						if mode == "dark" {
							want = dark[percent]
						}
					}
					if got := int(tester.Image().RGBAAt(340, 380).A); got < want-1 || got > want+1 {
						t.Fatalf("at %d%% painted panel alpha = %d, want %d", percent, got, want)
					}
				}
				window.showSettings, window.settingsSection = true, "appearance"
				window.settingsOpen = map[string]*ui.Signal[bool]{"appearance": ui.NewSignal(true)}
				window.syncNativeView()
				tester.Frame()
				if tester.HasText("Surface opacity") != customizable {
					t.Fatal("surface slider did not follow theme support")
				}
			})
		}
	}
}

func TestNativePreviewUsesTheConfiguredClipboardTextSize(t *testing.T) {
	window := nativeMain{theme: "macos", mode: "light", preferences: map[string]string{
		"app.theme": "macos", "app.font_main": "Georgia",
	}}
	for _, saved := range []string{"11", "18", ""} {
		window.preferences["app.clipboard_item_font_size"] = saved
		size := nativeItemSize.value(window.preferences)
		hover := window.previewAppearance().theme()
		resident := resolveNativeSurfaceAppearance(window.preferences, false).preview
		if hover.FontSize != float32(size) || resident.Tokens.FontSize != size ||
			hover.Font != "Georgia" || resident.Tokens.FontFamilies[0] != "Georgia" {
			t.Fatalf("clipboard preview typography differs: saved %q, hover %s/%g, pinned %v/%d",
				saved, hover.Font, hover.FontSize, resident.Tokens.FontFamilies, resident.Tokens.FontSize)
		}
	}
}

func TestNativeFontSelectionsStayVisibleBeforeAndAfterDiscovery(t *testing.T) {
	window := nativeMain{
		theme: "macos", mode: "dark", readingFonts: true,
		preferences: map[string]string{
			"app.language": "en", "app.font_main": "Saved Interface", "app.font_mono": "Saved Monospace",
		},
	}
	window.settingsUI = &nativeSettingsView{section: ui.NewSignal("interface"), bindings: make(map[uint64]func())}
	view := ui.NewTester(func() { window.typographySettings(ui.Current()) }, 365, 380)
	verify := func() {
		t.Helper()
		if !view.HasText("Saved Interface") || !view.HasText("Saved Monospace") {
			t.Fatalf("the selected fonts were hidden: %v", view.Texts())
		}
	}
	verify()
	window.readingFonts, window.fontsFailed = false, true
	window.syncSettingsView()
	view.Frame()
	verify()
	window.fontsFailed = false
	window.fontChoices = &nativeFontChoices{main: []string{"Installed Sans"}, mono: []string{"Installed Mono"}}
	window.syncSettingsView()
	view.Frame()
	verify()
}

func TestNativeApplicationSelectsFitTheirSettingsColumns(t *testing.T) {
	window := nativeMain{
		showSettings: true, settingsSection: "applications",
		preferences: map[string]string{"app.language": "en"},
	}
	defaults := map[string]string{"text": "/example/Example Editor", "rich_text": "/example/Example Writer", "code": "/example/System Editor",
		"image": "", "video": "", "url": ""}
	// Keep the initially discovered defaults and exercise a retry with more
	// installed apps as the choices update in the same view.
	window.applications.Complete(window.applications.Begin(false), defaultapps.Result{Defaults: defaults, ScanFailed: true})
	view := ui.NewTester(window.windowContent(), 800, 620)
	editor, editorOK := view.Find(window.text("system_default") + " (Example Editor)")
	writer, writerOK := view.Find(window.text("system_default") + " (Example Writer)")
	if !editorOK || !writerOK || editor.X+editor.W > writer.X || editor.Y != writer.Y {
		t.Fatalf("default applications do not fit their own columns: editor=%+v writer=%+v, visible %v", editor, writer, view.Texts())
	}
	systemCode := window.text("system_default") + " (System Editor)"
	if !view.HasText(systemCode) {
		t.Fatal("code did not show the system editor with no overrides")
	}
	window.preferences["app.text"] = `C:\Example\Text Editor.exe`
	window.syncNativeView()
	view.Frame()
	inherited := window.text("default_app_follow_text") + " (Text Editor)"
	if !view.HasText(inherited) || view.HasText(systemCode) {
		t.Fatalf("code did not show its inherited text handler: %v", view.Texts())
	}
	window.applications.Complete(window.applications.Begin(true), defaultapps.Result{Defaults: defaults,
		Installed: []defaultapps.Application{{Path: window.preferences["app.text"], Name: "My Text Editor"}}})
	window.syncNativeView()
	view.Frame()
	inherited = window.text("default_app_follow_text") + " (My Text Editor)"
	if !view.HasText(inherited) {
		t.Fatalf("code did not use the discovered application name: %v", view.Texts())
	}
	window.preferences["app.code"] = "/example/Code Editor"
	window.syncNativeView()
	view.Frame()
	if !view.HasText("Code Editor") || view.HasText(inherited) {
		t.Fatalf("code did not show its explicit handler: %v", view.Texts())
	}
}

func TestNativeUpdateChannelHelpFollowsTheSelectedChannel(t *testing.T) {
	window := nativeMain{showSettings: true, settingsSection: "about"}
	window.configured(map[string]string{"app.language": "en", protocol.SettingUpdateChannel: "preview"})
	view := ui.NewTester(window.windowContent(), 820, 680)
	label := window.settingsHelpLabel(window.text("updater_channel"))
	if err := view.Click(label); err != nil || !view.HasText(window.text("updater_preview_hint")) {
		t.Fatalf("preview channel help did not open: %v, visible %v", err, view.Texts())
	}
	scope := preferenceScope(protocol.RuntimeState{ServiceInstanceId: "host"})
	write := window.preferenceController.BeginWrite(scope, protocol.SettingUpdateChannel, "stable")
	window.syncNativeView()
	view.Frame()
	if !view.HasText(window.text("updater_stable_hint")) || view.HasText(window.text("updater_preview_hint")) {
		t.Fatalf("pending channel did not update the existing help: %v", view.Texts())
	}
	window.preferenceController.FinishWrite(write, scope)
	window.applySavedSetting(protocol.SettingUpdateChannel, "stable")
	window.syncNativeView()
	view.Frame()
	if !view.HasText(window.text("updater_stable_hint")) || view.HasText(window.text("updater_preview_hint")) {
		t.Fatalf("channel help retained the previous value: %v", view.Texts())
	}
}

func TestNativeSettingsFooterPublishesResetConfirmation(t *testing.T) {
	n := nativeMain{showSettings: true, session: t.Context(), presentation: newNativePresentation()}
	n.configured(map[string]string{"app.language": "en"})
	n.history.Reset(protocol.RuntimeState{ServiceInstanceId: "fixture"}, history.Filter{})
	view := ui.NewTester(func() {
		n.settingsFooter(ui.Current(), true)
	}, 720, 120)
	if err := view.Click(n.text("reset_defaults")); err != nil {
		t.Fatal(err)
	}
	if reset := n.presentation.dialogs.Peek().reset; reset == nil || reset != n.preferenceController.ResetConfirmation() {
		t.Fatal("the settings footer did not publish its reset confirmation")
	}
}

func TestNativeSettingsFieldHelpExpandsIndependently(t *testing.T) {
	window := nativeMain{showSettings: true, settingsSection: "appearance",
		preferences: map[string]string{"app.language": "en"},
		fontChoices: &nativeFontChoices{main: []string{"Example Sans"}, mono: []string{"Example Mono"}}}
	view := ui.NewTester(window.windowContent(), 850, 700)
	label := window.settingsHelpLabel(window.text("font_main", "Interface font"))
	hint := window.text("font_main_hint")
	if view.HasText(hint) {
		t.Fatal("font help was expanded when settings opened")
	}
	if err := view.Click(label); err != nil || !view.HasText(hint) {
		t.Fatalf("font help did not open: %v, visible: %v", err, view.Texts())
	}
	if view.HasText(window.text("font_mono_hint")) {
		t.Fatal("opening interface font help also opened monospace font help")
	}
	if err := view.Click(label); err != nil || view.HasText(hint) {
		t.Fatalf("font help did not close: %v", err)
	}
}

func TestNativeGeneralSettingsOrderAndKeyboardPreviewDependency(t *testing.T) {
	t.Setenv("XDG_SESSION_TYPE", "x11")
	t.Setenv("WAYLAND_DISPLAY", "")
	t.Setenv("WAYLAND_SOCKET", "")
	t.Setenv("DEZIRCLIP_DISABLE_LINUX_SERVICES", "")
	n := &nativeMain{preferences: map[string]string{
		"app.language": "en", "app.idle_destroy_enabled": "true", "app.sound_enabled": "true",
	}}
	n.settingsUI = &nativeSettingsView{section: ui.NewSignal("general"), bindings: make(map[uint64]func())}
	view := ui.NewTester(func() { n.generalSettings(ui.Current()) }, 390, 810)
	labels := []string{"autostart", "hide_tray_icon", "edge_docking", "follow_mouse", "idle_destroy_enabled", "idle_destroy_seconds",
		"sound_effects", "sound_volume", "paste_sound", "silent_start", "show_search_box", "scroll_top_button",
		"emoji_panel_enabled", "tag_manager_enabled", "arrow_key_selection", "preview_keyboard_enabled"}
	previousY := float32(-1)
	for _, label := range labels {
		box, found := view.Find(n.text(label))
		if !found || box.Y <= previousY {
			t.Fatalf("%s missing or out of order at %+v after y=%.1f", label, box, previousY)
		}
		previousY = box.Y
	}
	arrowLabel := n.text("arrow_key_selection")
	previewLabel := n.text("preview_keyboard_enabled")
	arrow, _ := view.Find(arrowLabel)
	preview, _ := view.Find(previewLabel)
	if preview.X-arrow.X < 17 {
		t.Fatalf("preview should be nested under arrow navigation: arrow=%+v preview=%+v", arrow, preview)
	}
	view.ClickAt(ui.Point{X: 365, Y: preview.Y + preview.H/2})
	if view.Focused(previewLabel) {
		t.Fatal("keyboard preview should be disabled when arrow navigation is off")
	}
	if err := view.Click(n.settingsHelpLabel(previewLabel)); err != nil || !view.HasText(n.text("preview_keyboard_enabled_hint")) {
		t.Fatalf("disabled preview should retain its help: %v", err)
	}
	if err := view.Click(n.settingsHelpLabel(previewLabel)); err != nil {
		t.Fatal(err)
	}
	n.preferences["app.arrow_key_selection"] = "true"
	n.syncSettingsView()
	view.Frame()
	preview, _ = view.Find(previewLabel)
	view.ClickAt(ui.Point{X: 365, Y: preview.Y + preview.H/2})
	if !view.Focused(previewLabel) {
		t.Fatal("keyboard preview should accept interaction when arrow navigation is on")
	}
}

func TestNativeSurfaceOpacityDragUpdatesThemedControls(t *testing.T) {
	window := nativeMain{theme: "liquid-glass", mode: "light", showSettings: true,
		preferences: map[string]string{"app.surface_opacity": "20", "app.language": "en"}}
	window.presentation = newNativePresentation()
	window.syncNativeView()
	view := ui.NewTester(func() {
		c := ui.Current()
		window.applyWindowTheme(c, window.preset().Tokens())
		palette := *c.Theme()
		palette.Background = style.Color{}
		c.SetTheme(&palette)
		window.drawSurfaceOpacity(c, window.currentSurfaceOpacity())
		window.settingsForm().Action(c, "Material sample", nil, false)
	}, 320, 180)
	label, found := view.Find("Surface opacity")
	if !found {
		t.Fatal("surface opacity slider is missing")
	}
	sample, found := view.Find("Material sample")
	if !found {
		t.Fatal("sample settings material is missing")
	}
	sampleX, sampleY := int(sample.X+5), int(sample.Y+sample.H/2)
	before := view.Image().RGBAAt(sampleX, sampleY).A
	y := label.Y + label.H + 8
	view.Press(ui.Point{X: 180, Y: y}, 0)
	view.MoveTo(ui.Point{X: 214, Y: y})
	view.Frame()
	view.Advance(250 * time.Millisecond)
	live := window.currentSurfaceOpacity()
	if live <= 20 || window.preferences["app.surface_opacity"] != "20" {
		t.Fatalf("drag has live opacity %d and stored value %s", live, window.preferences["app.surface_opacity"])
	}
	if got := view.Image().RGBAAt(sampleX, sampleY).A; got <= before {
		t.Fatalf("settings material alpha did not increase during drag: %d to %d", before, got)
	}
	view.MoveTo(ui.Point{X: 272, Y: y})
	if window.currentSurfaceOpacity() <= live {
		t.Fatal("repainting the material interrupted the ongoing slider drag")
	}
	view.Release(ui.Point{X: 272, Y: y})
	window.closeSettings()
	if window.surfaceOpacityDraft != nil {
		t.Fatal("closing settings retained a temporary opacity")
	}
}

func TestNativePreviewOpacityKeepsIndependentSetting(t *testing.T) {
	window := nativeMain{theme: "mica", mode: "dark", preferences: map[string]string{"app.surface_opacity": "20"}}
	if got := window.previewAppearance().theme().Background.A; got != 166 {
		t.Fatalf("preview without a stored setting = %d, want default alpha 166", got)
	}
	window.preferences["app.preview_opacity"] = "0"
	if got := window.previewAppearance().theme().Background.A; got != 0 {
		t.Fatalf("explicit preview alpha = %d, want 0", got)
	}
}

func TestNativePortraitSettingsRemainOpenWhenTheirBodyPublishes(t *testing.T) {
	n := nativeMain{showSettings: true, settingsStackScroll: ui.NewScrollState()}
	n.settingsUI = &nativeSettingsView{section: ui.NewSignal("general"), bindings: make(map[uint64]func())}
	n.presentation = newNativePresentation()
	const heading, body = "Data Management", "Profile path"
	panes := []nativeSettingsPane{{
		FormSection: patterns.FormSection{ID: "data", Label: heading},
		draw: func() {
			n.syncNativeView()
			ui.Text(body)
		},
	}}
	view := ui.NewTester(func() { n.settingsAccordion(ui.Current(), panes, false) }, 360, 600)
	if n.settingsPaneVisible("data") || view.HasText(body) {
		t.Fatal("the portrait data pane should start collapsed")
	}
	if err := view.Click(heading); err != nil {
		t.Fatal(err)
	}
	if !n.settingsPaneVisible("data") || !view.HasText(body) {
		t.Fatal("a settings refresh during mounting closed the portrait data pane")
	}
}

func TestNativeMainPrivacySettingsAreClosedOnReentry(t *testing.T) {
	for _, width := range []int{360, 700} {
		t.Run(strconv.Itoa(width), func(t *testing.T) {
			window := nativeMain{preferences: map[string]string{"app.language": "en"}}
			tester := ui.NewTester(window.windowContent(), float32(width), 650)
			click := func(label string) {
				t.Helper()
				if err := tester.Click(label); err != nil {
					t.Fatal(err)
				}
			}
			assertClosed := func() {
				t.Helper()
				if tester.HasText(window.text("privacy_protection")) {
					t.Fatal("privacy settings were expanded on entry")
				}
			}
			click("Settings")
			assertClosed()
			click("Privacy")
			if !tester.HasText(window.text("privacy_protection")) {
				t.Fatal("selecting Privacy did not open its settings")
			}
			click("Back")
			click("Settings")
			assertClosed()
			click("Back")

			window.showPrivacyRuleManager()
			window.syncNativeView()
			tester.Frame()
			if !tester.HasText("Privacy rules") {
				t.Fatal("the direct privacy rules shortcut did not open Privacy")
			}
			click("Back")
			click("Settings")
			assertClosed()
		})
	}
}

func TestNativePrivacyRulesShortcutRevealsTheManager(t *testing.T) {
	for _, width := range []int{360, 760} {
		t.Run(strconv.Itoa(width), func(t *testing.T) {
			const height = 300
			window := nativeMain{
				preferences: map[string]string{"app.language": "en"},
			}
			seedPrivacyRules(t, &window, protocol.PolicyRuleValue{Id: "example-rule", Kind: "ignore_source"})
			view := ui.NewTester(window.windowContent(), float32(width), float32(height))
			window.showPrivacyRuleManager()
			window.syncNativeView()
			view.Frame()
			view.Advance(250 * time.Millisecond)
			title, ok := view.Find(window.text("privacy_rules_title"))
			if !ok || title.H <= 0 || title.Y < 40 || title.Y > 105 {
				t.Fatalf("the privacy rules heading did not appear at the start of the settings viewport: %#v, found=%t", title, ok)
			}
			if !view.Focused(window.text("privacy_rules_manage")) {
				t.Fatal("the shortcut did not give the rules manager keyboard focus")
			}
			summary := window.text("privacy_source_unknown") + " · " + window.text("privacy_rule_ignore_source")
			if err := view.Click(summary); err != nil {
				t.Fatal(err)
			}
			view.Advance(250 * time.Millisecond)
			remove := window.text("privacy_rule_remove")
			visible := func() (ui.Rect, bool) {
				bounds, found := view.Find(remove)
				access, actionable := view.AccessByRole(ui.RoleButton, remove)
				center := bounds.Center()
				return bounds, found && actionable && !access.Disabled && access.Bounds.Contains(center)
			}
			for range 6 {
				if _, found := visible(); found {
					break
				}
				view.Scroll(ui.Point{X: float32(width) * 0.7, Y: 160}, 0, 60)
				view.Advance(250 * time.Millisecond)
			}
			if bounds, found := visible(); !found {
				t.Fatalf("scrolling did not reveal the remove action: %+v", bounds)
			}
			if err := view.Click(remove); err != nil || window.privacyRules.View().Confirmation != "example-rule" {
				bounds, _ := visible()
				access, _ := view.AccessByRole(ui.RoleButton, remove)
				t.Fatalf("the rule could not be removed from the same viewport: raw=%+v accessible=%+v: %v", bounds, access.Bounds, err)
			}
			window.closeSettings()
			window.syncNativeView()
			view.Frame()
			if state := window.privacyRules.View(); state.Confirmation != "" || state.Started {
				t.Fatal("closing settings left the rule confirmation active")
			}
		})
	}
}

func TestNativeBackupConfirmationFitsMinimumWindow(t *testing.T) {
	sourceSHA256 := strings.Repeat("a", 64)
	window := nativeMain{showSettings: true, settingsSection: "data", preferences: map[string]string{"app.language": "en"}}
	window.backup = native.NewBackupRestoreDialog()
	entries := make([]protocol.BackupPreviewRow, 10)
	for i := range entries {
		entries[i].Content = "This is an ordinary entry from the selected clipboard backup."
	}
	stageBackupRestore(t, window.backup, "fixture.json")
	if inspection, ok := window.backup.BeginInspection(backupTestAuthority); ok {
		window.backup.FinishInspection(inspection, backupTestAuthority, protocol.BackupInspection{SourceSha256: &sourceSHA256, Entries: entries}, nil)
	} else {
		t.Fatal("backup fixture did not start inspection")
	}
	const minWidth, minHeight = 250, 300
	tester := ui.NewTester(window.windowContent(), minWidth, minHeight)
	replace := window.text("data.import.replace")
	if err := tester.Click(replace); err != nil {
		mode, found := tester.Find(window.text("data.import.mode"))
		if !found {
			t.Fatal(err)
		}
		// The mode choices can wrap inside the scrollable body on a wider font.
		for range 4 {
			tester.Scroll(mode.Center(), 0, 24)
			tester.Advance(250 * time.Millisecond)
			if err = tester.Click(replace); err == nil {
				break
			}
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	if window.backup.CanSubmit() || !tester.HasText(window.text("native_backup_replace_confirm")) {
		t.Fatal("replacement mode must require explicit confirmation")
	}
	for _, label := range []string{"Cancel", "Import Clipboard History"} {
		button, ok := tester.AccessByRole(ui.RoleButton, label)
		bounds := button.Bounds
		if !ok || bounds.H <= 0 || bounds.Y < 0 || bounds.Y+bounds.H > minHeight {
			t.Errorf("%s is outside the minimum-size backup dialog: %+v", label, bounds)
		}
	}
}

func TestNativeBackupFormatsAndReplaceConfirmation(t *testing.T) {
	sourceSHA256 := strings.Repeat("a", 64)
	window := nativeMain{showSettings: true, settingsSection: "data", preferences: map[string]string{"app.language": "en"}}
	export := native.NewBackupExportDialog(backupTestAuthority)
	selection, ok := export.BeginSelection(backupTestAuthority)
	if !ok {
		t.Fatal("backup fixture did not start destination selection")
	}
	export.FinishSelection(selection, "fixture.json", backupTestAuthority, nil)
	if !export.CanSubmit() {
		t.Fatal("backup fixture did not accept the selected destination")
	}
	window.backup = export
	tester := ui.NewTester(window.windowContent(), 560, 420)
	if err := tester.Click("Encrypted backup"); err != nil {
		t.Fatal(err)
	}
	if !export.Encrypted() || export.CanSubmit() || !tester.HasText("CONFIRM PASSPHRASE") {
		t.Fatal("selecting a new backup format did not reset the output path and show encryption fields")
	}
	if err := tester.Click("Cancel"); err != nil || window.backup != nil {
		t.Fatalf("cancel did not close the backup dialog: %v", err)
	}
	restore := native.NewBackupRestoreDialog()
	stageBackupRestore(t, restore, "fixture.dzc")
	if inspection, ok := restore.BeginInspection(backupTestAuthority); ok {
		restore.FinishInspection(inspection, backupTestAuthority, protocol.BackupInspection{SourceSha256: &sourceSHA256, Entries: []protocol.BackupPreviewRow{{Content: "Sample backup entry"}}}, nil)
	} else {
		t.Fatal("backup fixture did not start inspection")
	}
	window.backup = restore
	window.syncNativeView()
	tester.Frame()
	password := "DECRYPTION PASSPHRASE"
	if tester.HasText(password) || !tester.HasText("Sample backup entry") || !restore.CanSubmit() {
		t.Fatalf("the detected JSON backup should show its preview at an encrypted filename: %v", tester.Texts())
	}
	stageBackupRestore(t, restore, "fixture.json")
	tester.Frame()
	if restore.CanSubmit() {
		t.Fatal("import was enabled before the new selection was inspected")
	}
	if inspection, ok := restore.BeginInspection(backupTestAuthority); ok {
		restore.FinishInspection(inspection, backupTestAuthority, protocol.BackupInspection{SourceSha256: &sourceSHA256, Encrypted: true}, nil)
	} else {
		t.Fatal("backup fixture did not start inspection")
	}
	tester.Frame()
	if !tester.HasText(password) || tester.HasText("Sample backup entry") {
		t.Fatalf("the detected encrypted backup should request a password at a JSON filename: %v", tester.Texts())
	}
	if err := tester.Click(window.text("data.import.replace")); err != nil {
		t.Fatal(err)
	}
	if restore.CanSubmit() {
		t.Fatal("selecting replacement must wait for explicit confirmation")
	}
	if err := tester.Click(window.text("native_backup_replace_confirm")); err != nil {
		t.Fatal(err)
	}
	if !restore.CanSubmit() {
		t.Fatal("checking the replacement confirmation did not update the form")
	}
}

func TestNativeAboutShowsTheUpdateCandidateInConfirmation(t *testing.T) {
	window := nativeMain{showSettings: true, settingsSection: "about", session: context.Background(),
		preferences: map[string]string{"app.language": "en"}}
	setHistoryInstance(&window.history, "fixture")
	window.updater.Configure("preview", false)
	now := time.Now()
	check := nativeUpdateCheck{Checked: now}
	if err := json.Unmarshal([]byte(`{"channel":"preview","status":"available","available":{"version":"2.0.0","artifact":{"url":"package","signature":"signature"}}}`), &check.Result); err != nil {
		t.Fatal(err)
	}
	window.updater.SetSupport("fixture-installer", "updater_support_nsis")
	window.updater.ApplyCheck("preview", false, &check)
	view := ui.NewTester(window.windowContent(), 760, 690)
	support := window.text("updater_support_nsis")
	if view.HasText(support) {
		t.Fatal("installation support help should start closed")
	}
	if err := view.Click(window.settingsHelpLabel(window.text("updater_title"))); err != nil || !view.HasText(support) {
		t.Fatalf("installation support help did not open: %v", err)
	}
	title := window.text("updater_confirm_title") + " v2.0.0"
	if err := view.Click(window.text("updater_install")); err != nil || !view.HasText(title) {
		t.Fatalf("install confirmation should name the chosen release: %v", err)
	}
	window.updater.ApplyCheck("preview", false, &nativeUpdateCheck{Result: nativeUpdateResult{Channel: "preview", Status: "current"}, Checked: now.Add(time.Second)})
	window.syncNativeView()
	view.Frame()
	if _, confirming := window.updater.Confirmation(); confirming || view.HasText(title) {
		t.Fatal("confirmation stayed open after the release became unavailable")
	}
}

func TestNativeUpdateProgressSurvivesClosingSettings(t *testing.T) {
	window := nativeMain{showSettings: true, settingsSection: "about", preferences: map[string]string{"app.language": "en"}}
	window.updater.Configure("preview", false)
	window.updater.ApplyInstallStatus(residentUpdateStatus{
		Progress: nativeInstallProgress{Phase: updateDownloading, Downloaded: 42, Total: 100},
	})
	tester := ui.NewTester(window.windowContent(), 640, 540)
	if !tester.HasText("42%") {
		t.Fatal("update download progress is missing from About")
	}
	if err := tester.Click(window.text("common_close")); err != nil {
		t.Fatal(err)
	}
	if state := window.updater.View(); window.showSettings || !state.Installing() || state.StartingInstall || !tester.HasText("42%") {
		t.Fatal("closing settings hid or cancelled the download")
	}
	window.updater.ApplyInstallStatus(residentUpdateStatus{Progress: nativeInstallProgress{Phase: updateInstalling}})
	window.syncNativeView()
	tester.Frame()
	if !tester.HasText(window.text("updater_installing")) || !tester.HasText(window.text("updater_verified")) {
		t.Fatal("install handoff is missing from the main view")
	}
	window.updater.ApplyInstallStatus(residentUpdateStatus{Failure: errUpdateVerification.Error()})
	window.updater.ApplyCheck("preview", false, &nativeUpdateCheck{Result: nativeUpdateResult{Channel: "preview", Status: "available"}, Checked: time.Now()})
	window.syncNativeView()
	tester.Frame()
	if !tester.HasText(window.text("updater_error_download_verify")) {
		t.Fatal("the failure was hidden after settings were closed")
	}
}

func TestNativeHistoryCardsResizeWithClipboardFont(t *testing.T) {
	const plain = "Fixture history text"
	const spaced = "Text with \r\n\t repeated  spacing"
	window := nativeMain{theme: "macos", mode: "light", preferences: map[string]string{"app.language": "en"}}
	setHistoryRows(&window.history, []protocol.DesktopEntry{
		{Id: 1, SourceApp: "Editor", ContentType: "text", Preview: plain, Tags: []string{}},
		{Id: 2, SourceApp: "Editor", ContentType: "text", Preview: spaced, Tags: []string{}},
	})
	for _, compact := range []string{"false", "true"} {
		window.preferences["app.compact_mode"] = compact
		window.preferences["app.clipboard_item_font_size"] = "11"
		tester := ui.NewTester(window.windowContent(), 360, 400)
		small, found := tester.Find(plain)
		if !found || !tester.HasText("Text with repeated spacing") {
			t.Fatal("history preview did not render using normalized display spacing")
		}
		window.applySavedSetting("app.clipboard_item_font_size", "18")
		window.syncNativeView()
		window.syncHistoryView()
		tester.Frame()
		large, found := tester.Find(plain)
		if !found || large.H-small.H < 7 {
			t.Fatalf("compact=%s: 11px card height %.1f, 18px card height %.1f", compact, small.H, large.H)
		}
	}
}

func TestNativeMainNavigationAndDismissal(t *testing.T) {
	for _, theme := range []string{"retro", "mica", "acrylic", "liquid-glass", "macos", "scifi"} {
		for _, mode := range []string{"light", "dark"} {
			t.Run(theme+"/"+mode, func(t *testing.T) {
				window := nativeMain{theme: theme, mode: mode, private: true, preferences: map[string]string{"app.color_mode": mode, "app.language": "en"}}
				setHistoryRows(&window.history, []protocol.DesktopEntry{{Id: 1, Preview: "Fixture history entry", SourceApp: "Editor", Tags: []string{"Work"}}})
				tester := ui.NewTester(window.windowContent(), 360, 400)
				if !tester.HasText("Fixture history entry") || !tester.HasText("Privacy session on · automatic history paused") ||
					!tester.HasText("End privacy session") {
					t.Fatal("main history and privacy banner did not render")
				}
				if bounds, ok := tester.Find("Work"); !ok || bounds.W < 18 || bounds.H == 0 {
					t.Fatalf("tag was clipped: %+v", bounds)
				}
				if err := tester.Click("Settings"); err != nil {
					t.Fatal(err)
				}
				if err := tester.Click("Appearance"); err != nil {
					t.Fatal(err)
				}
				if !tester.HasText("Color mode") || tester.HasText("Fixture history entry") {
					t.Fatal("settings navigation did not replace history")
				}
				if err := tester.Click("Back"); err != nil {
					t.Fatal(err)
				}
				if !tester.HasText("Fixture history entry") {
					t.Fatal("history did not return")
				}
				window.stopSession()
				window.syncNativeView()
				window.syncHistoryView()
				tester.Frame()
				if tester.HasText("Fixture history entry") || tester.HasText("Private session") {
					t.Fatal("dismissal retained old private session content")
				}
			})
		}
	}
}

func TestNativeWallpaperStaysBehindHistoryAndControls(t *testing.T) {
	n := nativeMain{theme: "liquid-glass", mode: "light", preferences: map[string]string{
		"app.language": "en", "app.surface_opacity": "20", "app.custom_background_opacity": "100", backgroundSetting: "synthetic.png",
	}}
	setHistoryInstance(&n.history, "test-service")
	setHistoryRows(&n.history, []protocol.DesktopEntry{{Id: 1, ContentType: "text", Preview: "Example history", Tags: []string{}}})
	view := ui.NewTester(n.windowContent(), 360, 410)
	before := view.Image().RGBAAt(340, 390)
	raster := image.NewRGBA(image.Rect(0, 0, 2, 2))
	background := color.RGBA{R: 25, G: 85, B: 170, A: 255}
	for y := range 2 {
		for x := range 2 {
			raster.SetRGBA(x, y, background)
		}
	}
	n.background = nativeBackground{key: n.backgroundKey(n.history.State()), bitmap: ui.NewBitmap(raster)}
	n.syncNativeView()
	view.Frame()
	after := view.Image().RGBAAt(340, 390)
	if after == background || after == before || after.A != 255 {
		t.Fatalf("wallpaper was not composited under the surface: before=%v wallpaper=%v after=%v", before, background, after)
	}
	if err := view.Click("Settings"); err != nil || !n.showSettings {
		t.Fatalf("wallpaper interfered with the controls: %v", err)
	}
}

func TestNativeBackgroundKeepsFocusedSearchAcrossAppearanceChanges(t *testing.T) {
	window := nativeMain{theme: "mica", mode: "light", preferences: map[string]string{
		"app.language": "en", "app.custom_background_opacity": "75",
	}}
	setHistoryInstance(&window.history, "fixture")
	view := ui.NewTester(window.windowContent(), 400, 420)
	if err := view.Click("Search clipboard…"); err != nil {
		t.Fatal(err)
	}
	view.Type("before")
	if window.query != "before" {
		t.Fatalf("clipboard search did not take focus: %q", window.query)
	}

	window.preferences[backgroundSetting] = "/fixture.png"
	window.background.key = window.backgroundKey(window.history.State())
	window.background.bitmap = ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 8, 8)))
	window.syncNativeView()
	view.Frame()
	view.Type(" added")
	if window.query != "before added" {
		t.Fatalf("adding a background moved focus away from clipboard search: %q", window.query)
	}

	window.preferences[nativeBackgroundOpacity.key] = "0"
	window.syncNativeView()
	view.Frame()
	view.Type(" hidden")
	if window.query != "before added hidden" {
		t.Fatalf("hiding the background moved focus away from clipboard search: %q", window.query)
	}
}

func TestNativeMainSearchShortcutWithoutFocusedControl(t *testing.T) {
	window := nativeMain{preferences: map[string]string{"app.show_search_box": "false", "app.language": "en"}}
	tester := ui.NewTester(window.windowContent(), 360, 400)
	if _, ok := tester.Find("Search clipboard…"); ok {
		t.Fatal("search box was initially visible")
	}
	tester.Key(ui.Ctrl, ui.KeyF)
	if _, ok := tester.Find("Search clipboard…"); !ok {
		t.Fatal("window shortcut did not reveal the search box")
	}
}

func TestNativeMainHistoryPaintsTagsAfterEntryUpdate(t *testing.T) {
	window := nativeMain{theme: "mica", mode: "light", preferences: map[string]string{"app.language": "en"}}
	row := protocol.DesktopEntry{Id: 1, SourceApp: "dzc", Preview: "Fixture entry", Tags: []string{}}
	setHistoryRows(&window.history, []protocol.DesktopEntry{row})
	tester := ui.NewTester(window.windowContent(), 750, 650)
	window.history.Reset(protocol.RuntimeState{}, history.Filter{})
	row.Tags = []string{"work"}
	setHistoryRows(&window.history, []protocol.DesktopEntry{row})
	window.list.Reset()
	window.syncHistoryView()
	tester.Frame()
	frame := tester.Image()
	color := nativeTagColor("work", false)
	for y := range frame.Bounds().Dy() {
		for x := range frame.Bounds().Dx() {
			at := frame.RGBAAt(x, y)
			if at.R == color.R && at.G == color.G && at.B == color.B && at.A == color.A {
				return
			}
		}
	}
	bounds, ok := tester.Find("work")
	t.Fatalf("tag color did not paint despite label=%t and bounds=%+v", ok, bounds)
}

func TestNativeScrollToTopOverlaysHistory(t *testing.T) {
	n := nativeMain{preferences: map[string]string{"app.language": "en"}}
	for i := 1; i <= 30; i++ {
		setHistoryRows(&n.history, append(historyFixtureRows(&n.history), protocol.DesktopEntry{
			Id: int64(i), Preview: "Example history row " + strconv.Itoa(i),
			SourceApp: "Editor", ContentType: "text", Tags: []string{},
		}))
	}
	tester := ui.NewTester(n.windowContent(), 500, 420)
	tester.Scroll(ui.Point{X: 220, Y: 250}, 0, 620)
	tester.Frame()
	button, ok := tester.Find("Scroll to top")
	if !ok || button.X+button.W >= 500 || button.Y+button.H >= 420 || n.historyScroll.Y() <= 0 {
		t.Fatalf("scroll control was not over the history viewport: %+v at scroll %+v", button, n.historyScroll)
	}
	if err := tester.Click("Scroll to top"); err != nil {
		t.Fatal(err)
	}
	tester.Frame()
	if first, _ := n.list.List.Visible(); first != 0 {
		t.Fatalf("first visible item after scrolling to top = %d", first)
	}
}

func TestNativeCompactHistoryToolbarOpensTagsFromTheHoveredCard(t *testing.T) {
	n := nativeMain{
		theme: "macos", mode: "dark", preferences: map[string]string{"app.language": "en", "app.compact_mode": "true"},
		session: context.Background(),
	}
	setHistoryInstance(&n.history, "test-service")
	setHistoryRows(&n.history, []protocol.DesktopEntry{
		{Id: 1, ContentType: "text", Preview: "Example text", Tags: []string{}},
		{Id: 2, ContentType: "files", Preview: "Example.pdf", Tags: []string{}},
	})
	view := ui.NewTester(n.windowContent(), 440, 400)
	textCard, ok := view.Find("Example text")
	if !ok {
		t.Fatal("text card did not render")
	}
	activeAction := func(label string) (ui.Rect, bool) {
		for _, control := range view.AccessAll() {
			if control.Role == ui.RoleButton && control.Name == label && !control.Disabled && !control.Offscreen {
				return control.Bounds, true
			}
		}
		return ui.Rect{}, false
	}
	if _, ok := activeAction("Edit tags"); ok {
		t.Fatal("a toolbar was visible before hovering")
	}
	view.MoveTo(ui.Point{X: textCard.X + 20, Y: textCard.Y + textCard.H/2})
	view.Advance(250 * time.Millisecond)
	previous := float32(0)
	for _, label := range []string{"Edit Item Content", "Open", "Pin entry", "Edit tags", "Delete entry"} {
		control, ok := activeAction(label)
		if !ok || control.X <= previous || control.Y >= textCard.Y+textCard.H/2 {
			t.Fatalf("unexpected position for %q: %+v in card %+v, found=%t", label, control, textCard, ok)
		}
		previous = control.X
	}
	if after, _ := view.Find("Example text"); after != textCard {
		t.Fatalf("showing the toolbar changed the card bounds: %+v -> %+v", textCard, after)
	}
	fileCard, ok := view.Find("Example.pdf")
	if !ok {
		t.Fatal("attachment card did not render")
	}
	view.MoveTo(ui.Point{X: fileCard.X + 20, Y: fileCard.Y + fileCard.H/2})
	view.Advance(250 * time.Millisecond)
	tags, ok := activeAction("Edit tags")
	if !ok || tags.Y >= fileCard.Y {
		t.Fatalf("the second card's toolbar should extend above its edge: %+v in %+v, found=%t", tags, fileCard, ok)
	}
	x, y := tags.X+tags.W/2, tags.Y+(fileCard.Y-tags.Y)/2
	view.MoveTo(ui.Point{X: x, Y: y})
	view.Advance(250 * time.Millisecond)
	if after, ok := activeAction("Edit tags"); !ok || after.Y+after.H <= fileCard.Y || after.Y >= fileCard.Y {
		t.Fatalf("moving into the floating part changed the active toolbar: %+v, found=%t", after, ok)
	}
	view.ClickAt(ui.Point{X: x, Y: y})
	if n.tags == nil || n.tags.form.ID() != 2 || !n.tags.open.Peek() {
		t.Fatalf("the attachment toolbar did not open its tag editor: %+v", n.tags)
	}
}

func stageBackupRestore(t *testing.T, form *native.BackupDialog, path string) {
	t.Helper()
	selection, ok := form.BeginSelection(backupTestAuthority)
	if !ok || !form.FinishSelection(selection, path, backupTestAuthority, nil) {
		t.Fatalf("could not stage backup fixture %s", path)
	}
}
