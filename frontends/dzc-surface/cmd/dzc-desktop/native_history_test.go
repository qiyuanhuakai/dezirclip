package main

import (
	"context"
	"errors"
	"image"
	"maps"
	"strings"
	"testing"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/disclosure"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/history"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/preview"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/privacytexts"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/taglibrary"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/patterns"
)

func TestHistoryKeyboardFocusStaysOnCard(t *testing.T) {
	n := nativeMain{theme: "liquid-glass", mode: "light", preferences: map[string]string{"app.language": "en", "app.compact_mode": "true"}}
	setHistoryRows(&n.history, []protocol.DesktopEntry{
		{Id: 1, ContentType: "text", Preview: "First entry"},
		{Id: 2, ContentType: "text", Preview: "Next entry"},
	})
	view := ui.NewTester(n.windowContent(), 440, 450)
	label := n.text("native_clipboard_history")
	r, ok := view.Find(label)
	if !ok {
		t.Fatal("missing history viewport")
	}
	x, y := int(r.Center().X), int(r.Y)-2
	before := view.Image().RGBAAt(x, y)
	if err := view.Focus(label); err != nil {
		t.Fatal(err)
	}
	view.Key(0, ui.KeyDown)
	view.Frame()
	if !n.list.List.FocusVisible() || n.history.SelectedIndex() != 1 {
		t.Fatal("keyboard focus or selection lost")
	}
	if got := view.Image().RGBAAt(x, y); got != before {
		t.Fatalf("history focus painted outside the list: %v -> %v", before, got)
	}
}

func TestNativeHiddenThumbnailReuseRequiresCurrentPublicHistory(t *testing.T) {
	state := protocol.RuntimeState{ServiceInstanceId: "thumbnail-fixture", PrivacyEpoch: 2, HistoryRevision: 5}
	n := nativeMain{}
	n.history.Reset(state, history.Filter{})
	bitmap := ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 384, 384)))
	for _, id := range []int64{1, 2, 3, -1, 4, 5, 6} {
		row := protocol.DesktopEntry{Id: id, Timestamp: 10, ContentType: "image", Tags: []string{}}
		switch id {
		case 1:
			row.Tags = nil
		case 2:
			row.IsExternal = true
		}
		setHistoryRows(&n.history, append(historyFixtureRows(&n.history), row))
		load := n.cardMedia.Begin(t.Context(), n.cardKey(row))
		n.cardMedia.Complete(load, nativeCardMedia{image: bitmap})
	}
	rows := append([]protocol.DesktopEntry(nil), historyFixtureRows(&n.history)...)
	n.retainCardThumbnails()
	n.stopSession()
	n.history.Reset(state, history.Filter{})
	setHistoryRows(&n.history, rows)
	for _, row := range rows {
		media, ready := n.mediaForCard(row)
		want := row.Id >= 3 && row.Id <= 5
		if ready != want || (media.image != nil) != want {
			t.Fatalf("row %d reuse = %v, want %v", row.Id, ready, want)
		}
	}
	row := rows[2]
	for _, latest := range []protocol.RuntimeState{
		{ServiceInstanceId: "restarted", PrivacyEpoch: 2, HistoryRevision: 5},
		{ServiceInstanceId: state.ServiceInstanceId, PrivacyEpoch: 3, HistoryRevision: 5},
		{ServiceInstanceId: state.ServiceInstanceId, PrivacyEpoch: 2, HistoryRevision: 6},
	} {
		setHistoryState(&n.history, latest)
		if _, ready := n.mediaForCard(row); ready {
			t.Fatalf("reused a thumbnail after the authorized state changed: %+v", latest)
		}
	}
	setHistoryState(&n.history, state)
	n.private = true
	if _, ready := n.mediaForCard(row); ready {
		t.Fatal("reused a thumbnail in a private session")
	}
}

func TestNativePreviewRecoversReadableTextAndKeepsProtectedRowsHidden(t *testing.T) {
	const invisible = "\u200b\u200e\ufeff\uFE0F\t"
	const body = "真实文本"
	n := nativeMain{preferences: map[string]string{"app.language": "en"}}
	row := protocol.DesktopEntry{Id: 2, Timestamp: 10, ContentType: "text", Tags: []string{}, Preview: invisible}
	row.Content = invisible + strings.Repeat(body, 200)
	if summary, placeholder := n.cardPresentation(row, nil); !strings.HasPrefix(summary, body) ||
		len([]rune(summary)) != 500 || placeholder != "" {
		t.Fatalf("expected readable text capped at 500 runes, got %d runes and %q", len([]rune(summary)), placeholder)
	}
	row.Content = ""
	if summary, placeholder := n.cardPresentation(row, nil); summary != "" || placeholder != n.text("clipboard_preview_empty") {
		t.Fatalf("empty card: %q, %q", summary, placeholder)
	}
	n.session, n.library = context.Background(), &Library{}
	setHistoryInstance(&n.history, "preview-fixture")
	key := n.cardKey(row)
	load := n.cardMedia.Begin(t.Context(), key)
	if _, placeholder := n.cardPresentation(row, nil); placeholder != n.text("clipboard_preview_loading") {
		t.Fatalf("pending card: %q", placeholder)
	}
	n.cardMedia.Complete(load, nativeCardMedia{failed: true})
	if _, placeholder := n.cardPresentation(row, nil); placeholder != n.text("clipboard_preview_unavailable") {
		t.Fatalf("failed card: %q", placeholder)
	}
	n.cardMedia.Complete(n.cardMedia.Begin(t.Context(), key), nativeCardMedia{summary: body})
	if summary, placeholder := n.cardPresentation(row, nil); summary != body || placeholder != "" {
		t.Fatalf("hydrated card: %q, %q", summary, placeholder)
	}
	row.Tags = nil
	if summary, placeholder := n.cardPresentation(row, nil); summary != "Sensitive content hidden" || placeholder != "" {
		t.Fatalf("protected preview reused the public cache: %q, %q", summary, placeholder)
	}
}

func TestNativeProtectedRowsExpireOutsideTheirVisibleVersion(t *testing.T) {
	visible := protocol.DesktopEntry{Id: 3, Timestamp: 22}
	changed := protocol.DesktopEntry{Id: 4, Timestamp: 32}
	offscreen := protocol.DesktopEntry{Id: 5, Timestamp: 42}
	n := nativeMain{}
	setHistoryRows(&n.history, []protocol.DesktopEntry{visible, changed, offscreen})
	setHistoryInstance(&n.history, "reveal-fixture")
	shown := seedProtectedBody(t, &n, visible, &nativeProtectedBody{})
	previousRow := changed
	previousRow.Timestamp--
	previous := seedProtectedBody(t, &n, previousRow, &nativeProtectedBody{})
	hidden := seedProtectedBody(t, &n, offscreen, &nativeProtectedBody{})

	n.pruneProtectedRows(0, 1)
	if shown.Err() != nil || n.protectedBody(visible) == nil {
		t.Fatal("the visible row lost its reveal")
	}
	if previous.Err() == nil || hidden.Err() == nil || n.protectedBody(changed) != nil || n.protectedBody(offscreen) != nil {
		t.Fatal("a stale or offscreen reveal survived")
	}
	n.resetPreviewSelection()
	if shown.Err() == nil || n.protectedBody(visible) != nil {
		t.Fatal("the presentation reset kept protected content")
	}
}

func TestNativeHistoryOCRUsesTheCurrentAuthorizedImage(t *testing.T) {
	const recognized = "Invoice 0842"
	status := "done"
	row := protocol.DesktopEntry{Id: 3, Timestamp: 22, ContentType: "image", OcrStatus: &status}
	n := nativeMain{preferences: map[string]string{"app.language": "en"}}
	n.history.Reset(protocol.RuntimeState{ServiceInstanceId: "fixture", PrivacyEpoch: 3}, history.Filter{})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	loaded := make(chan func() bool, 1)
	n.ocr.Open(ctx, n.ocrSource(row), func(context.Context, protocol.ManualOcrParams) (protocol.ManualOcrText, error) {
		text := recognized
		return protocol.ManualOcrText{Status: "done", Text: &text}, nil
	}, func(apply func() bool) { loaded <- apply })
	if !(<-loaded)() {
		t.Fatal("fixture did not load OCR")
	}
	cards := n.historyCards(false).Cards
	body := ui.NewSignal[*nativeProtectedBody](nil)
	revision := ui.NewSignal(row.Timestamp)
	activations := 0
	view := ui.NewTester(func() {
		c := ui.Current()
		n.applyWindowTheme(c, n.preset().Tokens())
		ui.Dynamic(func() {
			current := row
			current.Timestamp = revision.Get()
			badge, details := n.cardOCR(c, cards, current, body.Get(), n.history.Generation())
			cards.ItemCard(c, patterns.ContentCardOptions{
				Summary: "Fixture image", Detail: "12:30", MetaTrailing: badge, Details: details,
				Activate: func() { activations++ },
			})
		})
	}, 440, 210)
	toggleLabel, statusLabel := n.text("ocr_toggle_label"), n.text("ocr_done_label")
	if _, found := view.Find(toggleLabel); found || view.HasText(statusLabel) || view.HasText(recognized) {
		t.Fatal("a concealed image exposed its recognition status or text")
	}
	body.Set(&nativeProtectedBody{ocrStatus: "done"})
	view.Frame()
	if toggle, found := view.AccessByRole(ui.RoleDisclosure, toggleLabel); !found || !toggle.Expanded || !view.HasText(recognized) {
		t.Fatal("the current revealed image lost its recognition result")
	}
	if err := view.Click(recognized); err != nil || activations != 0 {
		t.Fatalf("clicking protected OCR should leave the card action alone: %v, activations %d", err, activations)
	}
	revision.Set(row.Timestamp + 1)
	view.Frame()
	if toggle, found := view.AccessByRole(ui.RoleDisclosure, toggleLabel); !found || toggle.Expanded || view.HasText(recognized) {
		t.Fatal("an image revision inherited previous recognition text")
	}
	n.pruneOCRPreview(0, -1)
	if _, open := n.ocr.PreviewSource(); open {
		t.Fatal("a row outside the visible history retained its OCR preview")
	}
}

func TestNativeMainHistoryFilterMatchesTagSearch(t *testing.T) {
	window := nativeMain{query: "  TaG:  Work notes  ", kind: "text"}
	if got := window.historyFilter(); got != (history.Filter{Tag: "Work notes", Kind: "text", Sort: "pinned"}) {
		t.Fatalf("tag-only search: %+v", got)
	}
	window.query = "tag: "
	if got := window.historyFilter(); got != (history.Filter{Kind: "text", Sort: "pinned"}) {
		t.Fatalf("empty tag selection: %+v", got)
	}
	window.query = " note "
	if got := window.historyFilter(); got != (history.Filter{Query: "note", Kind: "text"}) {
		t.Fatalf("text search: %+v", got)
	}
	window.tagLibrary = &nativeTagLibrary{Navigation: taglibrary.Navigation{Selected: "Work notes", Query: strings.Repeat("測", 280), Sort: "count"}}
	if got := window.historyFilter(); got != (history.Filter{Tag: "Work notes", Query: strings.Repeat("測", 256), Sort: "count"}) {
		t.Fatalf("tag-content search: %+v", got)
	}
}

func TestNativeHistoryReflowsWithoutBlankingUnchangedCards(t *testing.T) {
	const untouched = "The card that stays visible"
	state := protocol.RuntimeState{ServiceInstanceId: "host-a", PrivacyEpoch: 7, HistoryRevision: 10}
	n := nativeMain{preferences: map[string]string{"app.language": "en"}}
	n.history.Reset(state, history.Filter{})
	setHistoryRows(&n.history, []protocol.DesktopEntry{
		{Id: 1, ContentType: "text", Preview: "Delete this card", Tags: []string{}},
		{Id: 2, ContentType: "text", Preview: untouched, Tags: []string{}},
		{Id: 3, ContentType: "text", Preview: "Paste this card", Tags: []string{}},
	})
	n.history.SelectIndex(1)
	view := ui.NewTester(n.windowContent(), 400, 480)
	if !view.HasText(untouched) {
		t.Fatal("fixture card is not visible")
	}
	oldRead := n.history.Request()
	state.HistoryRevision++
	deleteID, pasteID, usage := int64(1), int64(3), "usage_changed"
	n.applyEvents(protocol.EventsResult{State: state, Events: []protocol.Event{
		{Event: protocol.EventKindEntryDeleted, State: state, Data: protocol.EventData{EntryId: &deleteID}},
		{Event: protocol.EventKindEntryUpdated, State: state, Data: protocol.EventData{EntryId: &pasteID, Status: &usage}},
	}})
	n.history.StartLoading()
	view.Frame()
	if !view.HasText(untouched) || !view.HasText("Paste this card") || view.HasText("Delete this card") {
		t.Fatalf("visible cards were not reconciled immediately: %v", view.Texts())
	}
	if n.history.Accepts(oldRead) || n.history.Request().Offset() != 0 {
		t.Fatal("refresh did not retire requests using the old offset")
	}
	reordered := []protocol.DesktopEntry{n.history.Row(1), n.history.Row(0)}
	if !n.history.Apply(n.history.Request(), history.Page{State: state, Rows: reordered}) || n.history.SelectedIndex() != 1 {
		t.Fatal("the replacement lost the selected entry or used the wrong order")
	}
	n.history.BeginRead(n.session, true)
	view.Frame()
	if !view.HasText(untouched) || view.HasText("Delete this card") {
		t.Fatal("the refreshed view lost an unchanged entry or brought a deleted one back")
	}
}

func TestNativePreviewOpacityPreservesLivePresentation(t *testing.T) {
	current := map[string]string{"app.theme": "macos", "app.preview_opacity": "65"}
	next := map[string]string{"app.theme": "macos", "app.preview_opacity": "24"}
	session := context.Background()
	control := &previewOpacityControl{value: 65, committed: 65, slider: ui.NewSignal(float64(65))}
	n := nativeMain{session: session, preferences: current, preview: &Preview{opacity: control}}
	n.preview.flyout.Replace(1, protocol.DesktopEntryParams{Id: 7}, true)
	defer n.preview.flyout.Clear()
	setHistoryRows(&n.history, []protocol.DesktopEntry{{Id: 7, Preview: "Still visible"}})
	generation := n.history.Generation()
	n.applyViewSettings(next)
	if n.session != session || n.history.Generation() != generation || n.history.Count() != 1 || n.preview.flyout.EntryID() != 7 {
		t.Fatal("preview opacity restarted the live presentation")
	}
	if control.value != 24 || control.committed != 24 || current["app.preview_opacity"] != "65" {
		t.Fatal("preview opacity did not apply in place, or rewrote an existing preference snapshot")
	}
	if control.applyPreference(24) {
		t.Fatal("the reconciled opacity requested another preview repaint")
	}
}

func TestNativeSettingsApplyInPlaceAcrossChannelAndToggles(t *testing.T) {
	session := context.Background()
	initial := map[string]string{"app.theme": "macos", "app.language": "en",
		protocol.SettingUpdateChannel: "stable", "app.emoji_panel_enabled": "true"}
	n := nativeMain{session: session, showSettings: true, settingsSection: "about"}
	n.configured(initial)
	setHistoryRows(&n.history, []protocol.DesktopEntry{{Id: 8, Preview: "Loaded once"}})
	n.historyScroll, n.settingsScroll, n.settingsStackScroll = fixtureScroll(t, 48), fixtureScroll(t, 120), fixtureScroll(t, 86)
	panel := n.emojiPanel()
	panel.query = "heart"
	setHistoryInstance(&n.history, "host")
	generation := n.history.Generation()
	scope := preferenceScope(n.history.State())
	n.preferenceController.Invalidate()
	read := n.preferenceController.BeginRead(scope, false)
	if n.applyViewSettings(map[string]string{
		"app.theme": "macos", "app.language": "en", "app.emoji_panel_enabled": "true",
		protocol.SettingUpdateChannel: "stable", "app.window_width": "720", nativeEmojiTabSetting: "symbols",
	}) || n.preferences["app.window_width"] != "720" || n.emojiTab() != "symbols" {
		t.Fatal("resizing or changing a hidden character tab should update the snapshot without repainting settings")
	}
	status := "view_settings_changed"
	if n.applyEvents(protocol.EventsResult{State: n.history.State(), Events: []protocol.Event{{
		Event: protocol.EventKindServiceStateChanged, Data: protocol.EventData{Status: &status},
	}}}) {
		t.Fatal("a settings notification should schedule reconciliation without repainting the page")
	}
	n.preferenceController.FinishRead(read, scope, false, true)
	if n.preferenceController.BeginRead(scope, false) == nil {
		t.Fatal("notification received during a snapshot read was lost")
	}
	n.applySavedSetting(protocol.SettingUpdateChannel, "preview")
	n.applySavedSetting(protocol.SettingUpdateAutoCheck, "true")
	n.applySavedSetting("app.sound_enabled", "true")
	n.applySavedSetting("app.window_pinned", "true")
	if state := n.updater.View(); state.Channel != "preview" || !state.Automatic || !n.pinned || !n.settingEnabled("app.sound_enabled", false) {
		t.Fatalf("saved choices did not reach the live controls: %+v", n.preferences)
	}
	n.applySavedSetting("app.window_pinned", "false")
	if n.session != session || n.history.Generation() != generation || n.history.SelectedID() != 8 || n.pinned ||
		n.settingsSection != "about" || !n.showSettings || n.settingsScroll.Y() != 120 ||
		n.settingsStackScroll.Y() != 86 || n.historyScroll.Y() != 48 || n.emoji != panel || n.emoji.query != "heart" {
		t.Fatal("a saved setting discarded the current presentation")
	}
	if initial[protocol.SettingUpdateChannel] != "stable" || initial["app.sound_enabled"] != "" {
		t.Fatal("settings write modified a previous snapshot")
	}
	if n.appearanceRevision != 0 || n.historyLayoutRevision != 0 || !n.appearanceMotionUntil.IsZero() {
		t.Fatal("independent settings started a window or history transition")
	}
	n.applySavedSetting("app.compact_mode", "true")
	if n.historyLayoutRevision != 1 || n.appearanceRevision != 0 {
		t.Fatal("compact mode should animate only the history layout")
	}
	n.applySavedSetting("app.color_mode", "dark")
	if n.appearanceMotionUntil.IsZero() || n.appearanceRevision != 0 {
		t.Fatal("color mode should animate colors without fading the whole panel")
	}
	n.applySavedSetting("app.theme", "liquid-glass")
	if n.appearanceRevision != 1 || n.settingsScroll.Y() != 120 || n.history.SelectedID() != 8 {
		t.Fatal("theme transition did not preserve the live settings and history")
	}
}

func TestNativeSettingsReconcileWithoutAFrameForHiddenControls(t *testing.T) {
	n := nativeMain{showSettings: true, settingsWide: true, settingsSection: "appearance"}
	n.configured(map[string]string{"app.theme": "macos", "app.language": "en"})
	changes := []struct {
		key, value, section string
	}{
		{"app.follow_mouse", "false", "general"},
		{"app.deduplicate", "false", "clipboard"},
		{"app.privacy_protection", "false", "privacy"},
		{"app.image", "/usr/bin/example", "applications"},
		{"app.screenshot_hotkey", "Ctrl+Shift+P", "tools"},
		{"app.quick_paste_layout", "ring", "tools"},
		{protocol.SettingUpdateChannel, "preview", "about"},
	}
	for _, setting := range changes {
		next := maps.Clone(n.preferences)
		next[setting.key] = setting.value
		if n.applyViewSettings(next) || n.preferences[setting.key] != setting.value {
			t.Fatalf("%s should update the saved value without redrawing Appearance", setting.key)
		}
		n.settingsSection = setting.section
		next = maps.Clone(n.preferences)
		delete(next, setting.key)
		if !n.applyViewSettings(next) {
			t.Fatalf("removing %s should update its visible control", setting.key)
		}
		n.settingsSection = "appearance"
	}
	n.settingsWide = false
	general := ui.NewSignal(false)
	n.settingsOpen = map[string]*ui.Signal[bool]{"general": general}
	if n.preferenceVisible("app.hide_tray_icon") || n.preferenceVisible("app.sound_volume") {
		t.Fatal("closed accordion sections should not request a frame")
	}
	general.Set(true)
	if !n.preferenceVisible("app.hide_tray_icon") || n.preferenceVisible("app.sound_volume") {
		t.Fatal("opening General should only make its enabled controls visible")
	}
	n.preferenceController.BeginWrite(preferenceScope(protocol.RuntimeState{ServiceInstanceId: "host"}), "app.sound_enabled", "true")
	if !n.preferenceVisible("app.sound_volume") {
		t.Fatal("optimistically expanded sound controls should receive updates while saving")
	}
}

func TestNativeCoveredHistoryDefersReadsUntilPanelCloses(t *testing.T) {
	for _, panel := range []string{"settings", "emoji"} {
		t.Run(panel, func(t *testing.T) {
			state := protocol.RuntimeState{ServiceInstanceId: "host", PrivacyEpoch: 1, HistoryRevision: 1}
			n := nativeMain{session: context.Background(), settingsSection: "clipboard"}
			n.showSettings, n.showEmoji = panel == "settings", panel == "emoji"
			n.history.Reset(state, history.Filter{})
			n.settingsScroll = fixtureScroll(t, 120)
			read, request, started := n.history.BeginRead(n.session, false)
			if !started {
				t.Fatal("fixture did not start an active read")
			}
			state.HistoryRevision++
			if n.applyEvents(protocol.EventsResult{State: state}) {
				t.Fatal("a covered history revision repainted the active panel")
			}
			if n.history.State() != state || n.history.Accepts(request) || read.Err() == nil || !n.history.Deferred() || n.history.Reading() {
				t.Fatal("a covered history revision did not retire the old read and defer the new one")
			}
			if n.settingsSection != "clipboard" || n.settingsScroll.Y() != 120 {
				t.Fatal("history activity changed the settings navigation")
			}
			// An unselected tag has no rows to fetch, so the real close handlers
			// can exercise deferred loading without a live Host.
			n.history.Reset(n.history.State(), history.Filter{Sort: "pinned"})
			if n.showSettings {
				n.closeSettings()
			} else {
				n.closeEmoji()
			}
			if n.showSettings || n.showEmoji || n.history.Deferred() {
				t.Fatal("closing the active panel did not service the deferred read")
			}
		})
	}
}

func TestNativeSupersededReadCannotFinishReplacement(t *testing.T) {
	state := protocol.RuntimeState{ServiceInstanceId: "host", PrivacyEpoch: 1, HistoryRevision: 1}
	n := nativeMain{session: context.Background()}
	n.history.Reset(state, history.Filter{})
	stale, oldRequest, _ := n.history.BeginRead(n.session, false)
	n.history.CancelPending()
	active, request, _ := n.history.BeginRead(n.session, false)
	if n.finishHistoryRead(oldRequest, history.Page{}, stale.Err()) || !n.history.Reading() || n.history.Failed() ||
		active == nil || active.Err() != nil {
		t.Fatal("the cancelled read changed the state of a replacement for the same page")
	}
	page := history.Page{State: state, Rows: []protocol.DesktopEntry{{Id: 8}}}
	if !n.finishHistoryRead(request, page, nil) || n.history.Reading() || n.history.Failed() || n.history.Count() != 1 {
		t.Fatal("the current read did not publish its page")
	}
}

func TestNativeHistoryReadFinishesBehindSettings(t *testing.T) {
	state := protocol.RuntimeState{ServiceInstanceId: "host", PrivacyEpoch: 1, HistoryRevision: 1}
	n := nativeMain{showSettings: true, session: context.Background()}
	n.history.Reset(state, history.Filter{})
	_, request, _ := n.history.BeginRead(n.session, false)
	page := history.Page{State: state, Rows: []protocol.DesktopEntry{{Id: 8}}}
	if n.finishHistoryRead(request, page, nil) || n.history.Reading() || n.history.Deferred() || n.history.Count() != 1 {
		t.Fatal("a successful read should update the cached rows without invalidating Settings")
	}
	_, request, _ = n.history.BeginRead(n.session, false)
	if n.finishHistoryRead(request, history.Page{}, errors.New("read failed")) ||
		n.history.Reading() || n.history.Failed() || !n.history.Deferred() {
		t.Fatal("a failed covered read should retry after closing Settings without flashing an error")
	}
}

func TestNativeSettingsKeepPresentationAcrossPrivacyEpochChanges(t *testing.T) {
	session, cancel := context.WithCancel(context.Background())
	initial := map[string]string{"app.language": "en", "app.privacy_protection": "true"}
	opacity := 44
	characters := &nativeCharacterResults{query: "heart"}
	n := nativeMain{
		session: session, stop: cancel, preferences: initial,
		showSettings: true, settingsSection: "privacy",
		settingsOpen:        map[string]*ui.Signal[bool]{"privacy": ui.NewSignal(true)},
		sourceExclusions:    privacytexts.Draft{Instance: "host", Value: "Draft", Dirty: true},
		surfaceOpacityDraft: &opacity, temporarySearch: true,
		emoji: &nativeEmojiPanel{
			query:   "heart",
			results: map[string]*nativeCharacterResults{"emoji": characters},
		},
	}
	n.history.Reset(protocol.RuntimeState{ServiceInstanceId: "host", PrivacyEpoch: 1}, history.Filter{})
	n.preferenceController.BeginWrite(preferenceScope(n.history.State()), "app.privacy_protection", "false")
	scope := n.emojiFavoriteScope()
	read, ok := n.emoji.favoriteModel.BeginRead(scope)
	if !ok || !n.emoji.favoriteModel.FinishRead(read, scope, []string{"private.png"}, "", nil) {
		t.Fatal("could not populate the fixture favorites")
	}
	setHistoryRows(&n.history, []protocol.DesktopEntry{{Id: 1, Preview: "old clipboard value"}})
	n.settingsScroll, n.settingsStackScroll = fixtureScroll(t, 120), fixtureScroll(t, 160)
	n.retireSession(true)
	if !n.showSettings || n.settingsSection != "privacy" || !n.settingsPaneVisible("privacy") ||
		n.settingsScroll.Y() != 120 || n.settingsStackScroll.Y() != 160 || !n.temporarySearch ||
		n.sourceExclusions.Value != "Draft" || n.surfaceOpacityDraft != &opacity ||
		n.displayedToggle("app.privacy_protection", true) {
		t.Fatal("renewing the privacy snapshot discarded settings or reverted the pending switch")
	}
	if session.Err() == nil || n.history.Count() != 0 || n.emoji.favoriteModel.Ready() || n.emoji.favoriteModel.Count() != 0 ||
		n.emoji.query != "heart" || n.emoji.results["emoji"] != characters {
		t.Fatal("renewing privacy must retire old reads and favorites while retaining the public character list")
	}
}

func TestNativeHistoryScrollsToTopWhenClearedSearchPageArrives(t *testing.T) {
	const filtered = "r8entry0082"
	session, cancel := context.WithCancel(context.Background())
	defer cancel()
	state := protocol.RuntimeState{ServiceInstanceId: "fixture"}
	n := nativeMain{
		theme: "mica", mode: "light", session: session, query: filtered,
		preferences: map[string]string{"app.language": "en", "app.compact_mode": "true"},
	}
	row := func(id int64) protocol.DesktopEntry {
		return protocol.DesktopEntry{Id: id, Preview: "History row", ContentType: "text", SourceApp: "Editor"}
	}
	n.history.Reset(state, history.Filter{Query: filtered})
	setHistoryRows(&n.history, []protocol.DesktopEntry{row(82)})
	view := ui.NewTester(n.windowContent(), 360, 400)
	view.Frame()
	if first, _ := n.list.List.Visible(); first != 0 || n.history.Count() != 1 || n.history.IDAt(0) != 82 {
		t.Fatal("expected the filtered row before clearing the search")
	}

	// Hold the read until the renderer has processed the empty frame.
	n.showSettings = true
	n.setClipboardQuery("")
	n.editQuery(false)
	n.showSettings = false
	view.Frame()
	if n.history.Count() != 0 {
		t.Fatal("clearing the query should retire the old result immediately")
	}

	_, request, started := n.history.BeginRead(session, false)
	if !started || request.Filter().Query != "" || request.Offset() != 0 {
		t.Fatal("expected the first unfiltered page after clearing the query")
	}
	rows := make([]protocol.DesktopEntry, 0, 40)
	for id := int64(112); id >= 73; id-- {
		rows = append(rows, row(id))
	}
	if !n.finishHistoryRead(request, history.Page{State: state, Rows: rows, Total: 40}, nil) {
		t.Fatal("expected the first page to commit to the visible view")
	}
	view.Frame()
	if first, _ := n.list.List.Visible(); first != 0 {
		t.Fatalf("first visible result after clearing the filter = %d, want 0", first)
	}

	n.list.List.ScrollTo(10, s.Start)
	view.Frame()
	beforeRefresh, _ := n.list.List.Visible()
	if beforeRefresh == 0 {
		t.Fatal("expected a scrolled viewport before refreshing history")
	}
	n.history.Reflow(state, nil)
	_, request, started = n.history.BeginRead(session, false)
	if !started || !request.ReplacesRange() {
		t.Fatal("expected to refresh the retained history range")
	}
	if !n.finishHistoryRead(request, history.Page{State: state, Rows: rows, Total: 40}, nil) {
		t.Fatal("expected the retained history refresh to commit")
	}
	view.Frame()
	if first, _ := n.list.List.Visible(); first != beforeRefresh {
		t.Fatalf("first visible result after refreshing = %d, want %d", first, beforeRefresh)
	}
}

func fixtureScroll(t *testing.T, offset float32) *ui.ScrollState {
	t.Helper()
	scroll := ui.NewScrollState()
	scroll.ScrollTo(0, offset)
	view := ui.NewTester(func() {
		ui.ScrollView().TrackScroll(scroll).Style(s.Width(100), s.Height(100)).Children(func() {
			ui.Column().Style(s.Height(500), s.Shrink(0))
		})
	}, 100, 100)
	view.Frame()
	if scroll.Y() != offset {
		t.Fatalf("fixture scroll offset = %v, want %v", scroll.Y(), offset)
	}
	return scroll
}

// View fixtures initialize the same model used by production frames.
func historyFixtureRows(model *history.Controller) []protocol.DesktopEntry {
	rows := make([]protocol.DesktopEntry, model.Count())
	for i := range rows {
		rows[i] = model.Row(i)
	}
	return rows
}

func seedHistoryFixture(model *history.Controller, state protocol.RuntimeState, rows []protocol.DesktopEntry, total uint64) {
	filter, selection, more := model.Filter(), model.SelectedIndex(), model.HasMore()
	model.Reset(state, filter)
	if !model.Apply(model.Request(), history.Page{State: state, Rows: rows, Total: total, More: more}) {
		panic("invalid history fixture")
	}
	model.SelectIndex(selection)
}

func setHistoryRows(model *history.Controller, rows []protocol.DesktopEntry, counts ...uint64) {
	total := model.Total()
	if len(counts) != 0 {
		total = counts[0]
	}
	seedHistoryFixture(model, model.State(), rows, total)
}

func setHistoryState(model *history.Controller, state protocol.RuntimeState) {
	seedHistoryFixture(model, state, historyFixtureRows(model), model.Total())
}

func setHistoryInstance(model *history.Controller, instance string) {
	state := model.State()
	state.ServiceInstanceId = instance
	setHistoryState(model, state)
}

func setHistoryRowTags(model *history.Controller, index int, tags []string) {
	rows := historyFixtureRows(model)
	rows[index].Tags = tags
	setHistoryRows(model, rows)
}

func seedProtectedBody(t *testing.T, n *nativeMain, row protocol.DesktopEntry, body *nativeProtectedBody) context.Context {
	t.Helper()
	scope := n.protectionScope(n.history.Generation())
	request, _ := n.disclosure.Begin(t.Context(), protectedRowKey(row), scope, true, true)
	if request == nil || n.disclosure.Complete(request, scope, true, body, true) != disclosure.Revealed {
		t.Fatal("failed to complete the reveal fixture")
	}
	return n.protectedContext(row)
}

func TestNativeCardThumbnailIdentityAndPressure(t *testing.T) {
	state := protocol.RuntimeState{ServiceInstanceId: "cards", PrivacyEpoch: 3, HistoryRevision: 12}
	n := nativeMain{preferences: map[string]string{}}
	n.history.Reset(state, history.Filter{})
	row := protocol.DesktopEntry{Id: 51, Timestamp: 31, ContentType: "image", Tags: []string{}}
	setHistoryRows(&n.history, []protocol.DesktopEntry{row})
	k := n.cardKey(row)
	if k.thumbnail(true).dimension >= k.dimension || n.iconKey(row).dimension != 16 {
		t.Fatalf("bad target dimensions %+v", k)
	}
	bitmap := ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 64, 64)))
	n.cardMedia.Complete(n.cardMedia.Begin(t.Context(), k), nativeCardMedia{image: bitmap})
	n.retainCardThumbnails()
	if _, ready := n.mediaForCard(row); !ready {
		t.Fatal("missing cached row")
	}
	for _, update := range []protocol.RuntimeState{{ServiceInstanceId: "other", PrivacyEpoch: 3}, {ServiceInstanceId: "cards", PrivacyEpoch: 4}} {
		setHistoryState(&n.history, update)
		if _, ready := n.mediaForCard(row); ready {
			t.Fatal("reused a different authorization")
		}
	}
	setHistoryState(&n.history, state)
	n.preferences["app.compact_mode"] = "true"
	if _, ready := n.mediaForCard(row); ready {
		t.Fatal("reused a different dimension")
	}
	n.preferences["app.compact_mode"] = "false"
	n.updateCardScale(2)
	if n.cardKey(row).dimension != 512 || n.iconKey(row).dimension != 32 || len(n.cardThumbnails.images) != 0 {
		t.Fatal("scale change kept stale image")
	}
	n.session, n.library = t.Context(), &Library{}
	for i := range 3 {
		saved := k
		saved.id = int64(i + 1)
		n.cardMedia.Begin(t.Context(), saved)
	}
	refreshed := 0
	v := ui.NewTester(func() {
		ui.Dynamic(func() {
			if _, ready := n.mediaForCard(row); ready {
				refreshed++
			}
		})
	}, 300, 300)
	v.Frame()
	if n.cardCapacity == nil || refreshed != 0 {
		t.Fatal("fourth card did not subscribe to capacity")
	}
	n.cardMedia.Invalidate(nil)
	n.cardMedia = preview.Cache[nativeCardKey, nativeCardMedia]{}
	load := n.cardMedia.Begin(t.Context(), n.cardKey(row))
	n.cardMedia.Complete(load, nativeCardMedia{image: bitmap})
	n.cardCapacity.Notify()
	v.Frame()
	if refreshed != 1 {
		t.Fatalf("mounted row refreshed %d times", refreshed)
	}
	n.retainCardThumbnails()
	n.invalidateCardMedia(map[int64]struct{}{row.Id: {}})
	if len(n.cardThumbnails.images) != 0 {
		t.Fatal("evicted image still available on reopen")
	}
}
