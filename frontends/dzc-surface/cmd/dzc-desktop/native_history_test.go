package main

import (
	"context"
	"errors"
	"image"
	"maps"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
)

func TestNativeHiddenThumbnailReuseRequiresCurrentPublicHistory(t *testing.T) {
	state := protocol.RuntimeState{ServiceInstanceId: "thumbnail-fixture", PrivacyEpoch: 2, HistoryRevision: 5}
	n := nativeMain{history: nativeHistory{state: state}}
	bitmap := ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 384, 384)))
	for id := int64(1); id <= 6; id++ {
		row := protocol.DesktopEntry{Id: id, Timestamp: 10, ContentType: "image", Tags: []string{}}
		switch id {
		case 1:
			row.Tags = nil
		case 2:
			row.IsExternal = true
		}
		n.history.rows = append(n.history.rows, row)
		n.cardMedia.finish(nativeCardKey{row.Id, row.Timestamp}, nativeCardMedia{image: bitmap})
	}
	rows := append([]protocol.DesktopEntry(nil), n.history.rows...)
	n.retainCardThumbnails()
	n.stopSession()
	n.history.state, n.history.rows = state, rows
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
		n.history.state = latest
		if _, ready := n.mediaForCard(row); ready {
			t.Fatalf("reused a thumbnail after the authorized state changed: %+v", latest)
		}
	}
	n.history.state, n.private = state, true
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
	n.history.state.ServiceInstanceId = "preview-fixture"
	key := nativeCardKey{row.Id, row.Timestamp}
	n.cardMedia.begin(key)
	if _, placeholder := n.cardPresentation(row, nil); placeholder != n.text("clipboard_preview_loading") {
		t.Fatalf("pending card: %q", placeholder)
	}
	n.cardMedia.finish(key, nativeCardMedia{failed: true})
	if _, placeholder := n.cardPresentation(row, nil); placeholder != n.text("clipboard_preview_unavailable") {
		t.Fatalf("failed card: %q", placeholder)
	}
	n.cardMedia.finish(key, nativeCardMedia{summary: body})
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
	n := nativeMain{history: nativeHistory{rows: []protocol.DesktopEntry{visible, changed, offscreen}}}
	n.protectedRows = make(map[nativeCardKey]*nativeProtectedRow)
	add := func(key nativeCardKey) context.Context {
		ctx, cancel := context.WithCancel(context.Background())
		t.Cleanup(cancel)
		n.protectedRows[key] = &nativeProtectedRow{cancel: cancel, body: &nativeProtectedBody{}}
		return ctx
	}
	shown := add(nativeCardKey{visible.Id, visible.Timestamp})
	previous := add(nativeCardKey{changed.Id, changed.Timestamp - 1})
	hidden := add(nativeCardKey{offscreen.Id, offscreen.Timestamp})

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
	status := "done"
	row := protocol.DesktopEntry{Id: 3, Timestamp: 22, ContentType: "image", OcrStatus: &status}
	n := nativeMain{ocrPreview: &nativeOCRPreview{key: nativeCardKey{3, 22}, text: "Invoice 0842"}}
	if badge, result := n.cardOCR(row, nil, 0); badge != nil || result != nil {
		t.Fatal("a concealed image exposed its recognition status or text")
	}
	body := &nativeProtectedBody{ocrStatus: "done"}
	if badge, result := n.cardOCR(row, body, 0); badge == nil || result == nil || !result.Expanded || result.Text != "Invoice 0842" {
		t.Fatal("the current revealed image lost its recognition result")
	}
	row.Timestamp++
	if _, result := n.cardOCR(row, body, 0); result == nil || result.Expanded || result.Text != "" {
		t.Fatal("an image revision inherited previous recognition text")
	}
}

func TestNativeMainHistoryFilterMatchesTagSearch(t *testing.T) {
	window := nativeMain{query: "  TaG:  Work notes  ", kind: "text"}
	if got := window.historyFilter(); got != (nativeHistoryFilter{tag: "Work notes", kind: "text", sort: "pinned"}) {
		t.Fatalf("tag-only search: %+v", got)
	}
	window.query = "tag: "
	if got := window.historyFilter(); got != (nativeHistoryFilter{kind: "text", sort: "pinned"}) {
		t.Fatalf("empty tag selection: %+v", got)
	}
	window.query = " note "
	if got := window.historyFilter(); got != (nativeHistoryFilter{query: "note", kind: "text"}) {
		t.Fatalf("text search: %+v", got)
	}
	window.tagLibrary = &nativeTagLibrary{selected: "Work notes", query: strings.Repeat("測", 280), sort: "count"}
	if got := window.historyFilter(); got != (nativeHistoryFilter{tag: "Work notes", query: strings.Repeat("測", 256), sort: "count"}) {
		t.Fatalf("tag-content search: %+v", got)
	}
}

func TestNativeHistoryFencesRowsAcrossPresentationAndPrivacyChanges(t *testing.T) {
	state := protocol.RuntimeState{ServiceInstanceId: "host-a", PrivacyEpoch: 7, HistoryRevision: 10}
	var history nativeHistory
	filter := nativeHistoryFilter{query: "clipboard", kind: "text"}
	history.reset(state, filter)
	first := history.request()
	initialPage := nativeHistoryPage{state: state, rows: []protocol.DesktopEntry{{Id: 1, Preview: "Fixture"}}, more: true}
	if !history.apply(first, initialPage) || len(history.rows) != 1 || !history.more {
		t.Fatal("fresh first page did not commit")
	}
	next := history.request()
	drifted := nativeHistoryPage{state: state, rows: []protocol.DesktopEntry{{Id: 2}}}
	drifted.state.HistoryRevision++
	if history.apply(next, drifted) || len(history.rows) != 1 {
		t.Fatal("page with a moved cursor committed over the previous revision")
	}

	for _, changed := range []protocol.RuntimeState{
		{ServiceInstanceId: "host-b", PrivacyEpoch: state.PrivacyEpoch, HistoryRevision: state.HistoryRevision},
		{ServiceInstanceId: state.ServiceInstanceId, PrivacyEpoch: state.PrivacyEpoch + 1, HistoryRevision: state.HistoryRevision},
		state,
	} {
		history.reset(changed, filter)
		if history.apply(first, initialPage) || len(history.rows) != 0 || history.selected != -1 {
			t.Fatalf("previous presentation committed after reset to %+v", changed)
		}
	}
}

func TestNativeHistoryReflowsWithoutBlankingUnchangedCards(t *testing.T) {
	const untouched = "The card that stays visible"
	state := protocol.RuntimeState{ServiceInstanceId: "host-a", PrivacyEpoch: 7, HistoryRevision: 10}
	n := nativeMain{preferences: map[string]string{"app.language": "en"}}
	n.history.reset(state, nativeHistoryFilter{})
	n.history.rows = []protocol.DesktopEntry{
		{Id: 1, ContentType: "text", Preview: "Delete this card", Tags: []string{}},
		{Id: 2, ContentType: "text", Preview: untouched, Tags: []string{}},
		{Id: 3, ContentType: "text", Preview: "Paste this card", Tags: []string{}},
	}
	n.history.selected = 1
	view := ui.NewTester(n.view, 400, 480)
	if !view.HasText(untouched) {
		t.Fatal("fixture card is not visible")
	}
	oldRead := n.history.request()
	state.HistoryRevision++
	deleteID, pasteID, usage := int64(1), int64(3), "usage_changed"
	n.applyEvents(protocol.EventsResult{State: state, Events: []protocol.Event{
		{Event: protocol.EventKindEntryDeleted, State: state, Data: protocol.EventData{EntryId: &deleteID}},
		{Event: protocol.EventKindEntryUpdated, State: state, Data: protocol.EventData{EntryId: &pasteID, Status: &usage}},
	}})
	n.reading = true
	view.Frame()
	if !view.HasText(untouched) || !view.HasText("Paste this card") || view.HasText("Delete this card") {
		t.Fatalf("visible cards were not reconciled immediately: %v", view.Texts())
	}
	if n.history.accepts(oldRead) || n.history.request().offset != 0 {
		t.Fatal("refresh did not retire requests using the old offset")
	}
	reordered := []protocol.DesktopEntry{n.history.rows[1], n.history.rows[0]}
	if !n.history.apply(n.history.request(), nativeHistoryPage{state: state, rows: reordered}) || n.history.selected != 1 {
		t.Fatal("the replacement lost the selected entry or used the wrong order")
	}
	n.reading = false
	view.Frame()
	if !view.HasText(untouched) || view.HasText("Delete this card") {
		t.Fatal("the refreshed view lost an unchanged entry or brought a deleted one back")
	}
}

func TestNativeHistoryKeepsNoRowsAcrossUnknownRevisions(t *testing.T) {
	current := protocol.RuntimeState{ServiceInstanceId: "host-a", PrivacyEpoch: 7, HistoryRevision: 10}
	next := current
	next.HistoryRevision += 2
	id := int64(3)
	if _, ok := historyRefreshEntries(current, protocol.EventsResult{State: next, Events: []protocol.Event{
		{Event: protocol.EventKindEntryUpdated, State: next, Data: protocol.EventData{EntryId: &id}},
	}}); ok {
		t.Fatal("an unaccounted-for revision permitted stale rows to remain visible")
	}
	next.HistoryRevision--
	if affected, ok := historyRefreshEntries(current, protocol.EventsResult{State: next, Events: []protocol.Event{
		{Event: protocol.EventKindEntryUpdated, State: next, Data: protocol.EventData{EntryId: &id}},
	}}); !ok || len(affected) != 1 {
		t.Fatal("a changed entry must be dropped pending its new authorized body")
	}
	next.PrivacyEpoch++
	if _, ok := historyRefreshEntries(current, protocol.EventsResult{State: next}); ok {
		t.Fatal("a privacy epoch change permitted stale rows to remain visible")
	}
}

func TestNativeHistoryRangeDoesNotMixRevisions(t *testing.T) {
	state := protocol.RuntimeState{ServiceInstanceId: "host-a", PrivacyEpoch: 7, HistoryRevision: 20}
	for _, drift := range []bool{false, true} {
		request := nativeHistoryRequest{state: state, refreshLimit: 2}
		page, err := readNativeHistoryRange(context.Background(), request, func(_ context.Context, request nativeHistoryRequest) (nativeHistoryPage, error) {
			next := state
			if request.offset == 1 && drift {
				next.HistoryRevision++
			}
			return nativeHistoryPage{state: next, rows: []protocol.DesktopEntry{{Id: int64(request.offset) + 1}}, more: request.offset == 0}, nil
		})
		if drift && err == nil || !drift && (err != nil || len(page.rows) != 2 || page.rows[1].Id != 2) {
			t.Fatalf("revision drift=%t: collected %+v, err=%v", drift, page, err)
		}
	}
}

func TestNativePreviewOpacityPreservesLivePresentation(t *testing.T) {
	current := map[string]string{"app.theme": "macos", "app.preview_opacity": "65"}
	next := map[string]string{"app.theme": "macos", "app.preview_opacity": "24"}
	session := context.Background()
	control := &previewOpacityControl{value: 65, committed: 65, slider: 65}
	n := nativeMain{session: session, preferences: current, preview: &Preview{entryID: 7, opacity: control}}
	n.history.rows = []protocol.DesktopEntry{{Id: 7, Preview: "Still visible"}}
	n.history.generation = 2
	n.applyViewSettings(next)
	if n.session != session || n.history.generation != 2 || len(n.history.rows) != 1 || n.preview.entryID != 7 {
		t.Fatal("preview opacity restarted the live presentation")
	}
	if control.value != 24 || control.committed != 24 || current["app.preview_opacity"] != "65" {
		t.Fatal("preview opacity did not apply in place, or rewrote an existing preference snapshot")
	}
	if control.applyPreference(24) {
		t.Fatal("the reconciled opacity requested another preview repaint")
	}
}

func TestNativePinUpdatesVisibleRowsWithoutDiscardingTheLoadedRange(t *testing.T) {
	state := protocol.RuntimeState{ServiceInstanceId: "host", PrivacyEpoch: 1, HistoryRevision: 20}
	h := nativeHistory{state: state, selected: 1, rows: []protocol.DesktopEntry{
		{Id: 7, Preview: "Unchanged"}, {Id: 8, Preview: "Selected"},
	}}
	id := int64(8)
	for _, status := range []string{"pin_set", "pin_cleared"} {
		next := h.state
		next.HistoryRevision++
		events := protocol.EventsResult{State: next, Events: []protocol.Event{{
			Event: protocol.EventKindEntryUpdated, State: next, Data: protocol.EventData{EntryId: &id, Status: &status},
		}}}
		affected, ok := historyRefreshEntries(h.state, events)
		if !ok || len(affected) != 0 {
			t.Fatalf("pin invalidated the visible row: %v", affected)
		}
		h.applyPinEvents(events.Events)
		h.reflow(next, affected)
		if len(h.rows) != 2 || h.selectedID() != 8 || h.rows[1].Preview != "Selected" ||
			h.rows[1].IsPinned != (status == "pin_set") {
			t.Fatalf("view lost its rows, selection or pin state: %+v", h)
		}
	}
}

func TestNativeSettingsApplyInPlaceAcrossChannelAndToggles(t *testing.T) {
	session := context.Background()
	initial := map[string]string{"app.theme": "macos", "app.language": "en",
		protocol.SettingUpdateChannel: "stable", "app.emoji_panel_enabled": "true"}
	n := nativeMain{session: session, showSettings: true, settingsSection: "about"}
	n.configured(initial)
	n.history = nativeHistory{
		generation: 9, selected: 0,
		rows: []protocol.DesktopEntry{{Id: 8, Preview: "Loaded once"}},
	}
	n.historyScroll.Y, n.settingsScroll.Y, n.settingsStackScroll.Y = 48, 120, 86
	panel := n.emojiPanel()
	panel.query = "heart"
	n.history.state.ServiceInstanceId = "host"
	n.readingViewSettings = true
	if n.applyViewSettings(map[string]string{
		"app.theme": "macos", "app.language": "en", "app.emoji_panel_enabled": "true",
		protocol.SettingUpdateChannel: "stable", "app.window_width": "720", nativeEmojiTabSetting: "symbols",
	}) || n.preferences["app.window_width"] != "720" || n.emojiTab() != "symbols" {
		t.Fatal("resizing or changing a hidden character tab should update the snapshot without repainting settings")
	}
	status := "view_settings_changed"
	if n.applyEvents(protocol.EventsResult{State: n.history.state, Events: []protocol.Event{{
		Event: protocol.EventKindServiceStateChanged, Data: protocol.EventData{Status: &status},
	}}}) || !n.viewSettingsDirty {
		t.Fatal("a settings notification should schedule reconciliation without repainting the page")
	}
	n.applySavedSetting(protocol.SettingUpdateChannel, "preview")
	n.applySavedSetting(protocol.SettingUpdateAutoCheck, "true")
	n.applySavedSetting("app.sound_enabled", "true")
	n.applySavedSetting("app.window_pinned", "true")
	if n.updater.channel != "preview" || !n.updater.automatic || !n.pinned || !n.settingEnabled("app.sound_enabled", false) {
		t.Fatalf("saved choices did not reach the live controls: %+v", n.preferences)
	}
	n.applySavedSetting("app.window_pinned", "false")
	if n.session != session || n.history.generation != 9 || n.history.selectedID() != 8 || n.pinned ||
		n.settingsSection != "about" || !n.showSettings || n.settingsScroll.Y != 120 ||
		n.settingsStackScroll.Y != 86 || n.historyScroll.Y != 48 || n.emoji != panel || n.emoji.query != "heart" {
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
	if n.appearanceRevision != 1 || n.settingsScroll.Y != 120 || n.history.selectedID() != 8 {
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
	closed := false
	n.settingsOpen = map[string]*bool{"general": &closed}
	if n.preferenceVisible("app.hide_tray_icon") || n.preferenceVisible("app.sound_volume") {
		t.Fatal("closed accordion sections should not request a frame")
	}
	closed = true
	if !n.preferenceVisible("app.hide_tray_icon") || n.preferenceVisible("app.sound_volume") {
		t.Fatal("opening General should only make its enabled controls visible")
	}
	n.pendingSettings = map[string]string{"app.sound_enabled": "true"}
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
			n.history.reset(state, nativeHistoryFilter{})
			n.settingsScroll.Y = 120
			read, cancel := context.WithCancel(n.session)
			defer cancel()
			n.stopRead, n.reading = cancel, true
			request := n.history.request()
			state.HistoryRevision++
			if n.applyEvents(protocol.EventsResult{State: state}) {
				t.Fatal("a covered history revision repainted the active panel")
			}
			if n.history.state != state || n.history.accepts(request) || read.Err() == nil || !n.historyNeedsLoad || n.reading {
				t.Fatal("a covered history revision did not retire the old read and defer the new one")
			}
			if n.settingsSection != "clipboard" || n.settingsScroll.Y != 120 {
				t.Fatal("history activity changed the settings navigation")
			}
			// An unselected tag has no rows to fetch, so the real close handlers
			// can exercise deferred loading without a live Host.
			n.history.filter.sort = "pinned"
			if n.showSettings {
				n.closeSettings()
			} else {
				n.closeEmoji()
			}
			if n.showSettings || n.showEmoji || n.historyNeedsLoad {
				t.Fatal("closing the active panel did not service the deferred read")
			}
		})
	}
}

func TestNativeHistoryReadFinishesBehindSettings(t *testing.T) {
	state := protocol.RuntimeState{ServiceInstanceId: "host", PrivacyEpoch: 1, HistoryRevision: 1}
	n := nativeMain{showSettings: true, reading: true}
	n.history.reset(state, nativeHistoryFilter{})
	request := n.history.request()
	page := nativeHistoryPage{state: state, rows: []protocol.DesktopEntry{{Id: 8}}}
	if n.finishHistoryRead(request, page, nil) || n.reading || n.historyNeedsLoad || len(n.history.rows) != 1 {
		t.Fatal("a successful read should update the cached rows without invalidating Settings")
	}
	n.reading = true
	if n.finishHistoryRead(n.history.request(), nativeHistoryPage{}, errors.New("read failed")) ||
		n.reading || n.failed || !n.historyNeedsLoad {
		t.Fatal("a failed covered read should retry after closing Settings without flashing an error")
	}
}

func TestNativeSettingsKeepPresentationAcrossPrivacyEpochChanges(t *testing.T) {
	session, cancel := context.WithCancel(context.Background())
	initial := map[string]string{"app.language": "en", "app.privacy_protection": "true"}
	open := true
	opacity := 44
	characters := &nativeCharacterResults{query: "heart"}
	n := nativeMain{
		session: session, stop: cancel, preferences: initial,
		showSettings: true, settingsSection: "privacy",
		settingsOpen:        map[string]*bool{"privacy": &open},
		pendingSettings:     map[string]string{"app.privacy_protection": "false"},
		sourceExclusions:    nativePrivacyTextDraft{instance: "host", value: "Draft", dirty: true},
		surfaceOpacityDraft: &opacity, temporarySearch: true,
		emoji: &nativeEmojiPanel{
			query: "heart",
			paths: []string{"private.png"}, ready: true,
			results: map[string]*nativeCharacterResults{"emoji": characters},
		},
	}
	n.history.reset(protocol.RuntimeState{ServiceInstanceId: "host", PrivacyEpoch: 1}, nativeHistoryFilter{})
	n.history.rows = []protocol.DesktopEntry{{Id: 1, Preview: "old clipboard value"}}
	n.settingsScroll.Y, n.settingsStackScroll.Y = 120, 160
	n.retireSession(true)
	if !n.showSettings || n.settingsSection != "privacy" || !*n.settingsOpen["privacy"] ||
		n.settingsScroll.Y != 120 || n.settingsStackScroll.Y != 160 || !n.temporarySearch ||
		n.sourceExclusions.value != "Draft" || n.surfaceOpacityDraft != &opacity ||
		n.displayedToggle("app.privacy_protection", true) {
		t.Fatal("renewing the privacy snapshot discarded settings or reverted the pending switch")
	}
	if session.Err() == nil || len(n.history.rows) != 0 || n.emoji.ready || len(n.emoji.paths) != 0 ||
		n.emoji.query != "heart" || n.emoji.results["emoji"] != characters {
		t.Fatal("renewing privacy must retire old reads and favorites while retaining the public character list")
	}
}
