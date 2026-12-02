package main

import (
	"context"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/history"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/historyhost"
	"log"
	"runtime"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/internal/desktop/application"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/internal/desktop/native"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/internal/desktop/platform"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/internal/model"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/uikit"
)

// All state below belongs to the main event thread. Reads stay on worker
// goroutines and carry a presentation context and a snapshot ticket.
type nativeMain struct {
	system  *application.SystemSettings
	winV    nativeWinVState
	window  *mygo.Window
	shell   *DesktopShell
	library *Library
	actions *History
	preview *Preview

	session               context.Context
	stop                  context.CancelFunc
	stopRead              context.CancelFunc
	searchTimer           *time.Timer
	resume                uint64
	history               history.Model
	cardMedia             nativeVisibleCache[nativeCardKey, nativeCardMedia]
	cardThumbnails        nativeCardThumbnails
	ocrPreview            *nativeOCRPreview
	ocrJob                nativeOCRJob
	ocrEngine             *protocol.OcrEngineInfo
	ocrEngineLoading      bool
	ocrEngineFailed       bool
	protectedRows         map[nativeCardKey]*nativeProtectedRow
	cardTagColors         map[string]string
	readingTagColors      bool
	tagColorRevision      uint64
	list                  uikit.HistoryListState
	listSelection         int
	historyScroll         ui.ScrollState
	searchWheel           float32
	towardsTop            time.Time
	preferences           map[string]string
	query, kind           string
	theme, mode           string
	importedThemes        []protocol.DesktopThemePackage
	importedTheme         *nativeTheme
	appearanceBusy        bool
	appearanceMotionUntil time.Time
	appearanceRevision    uint64
	historyLayoutRevision uint64
	shownHistoryLayout    uint64
	background            nativeBackground
	systemDark            bool
	windows11             bool
	focusSearch           bool
	temporarySearch       bool
	showSettings          bool
	showEmoji             bool
	emoji                 *nativeEmojiPanel
	settingsSection       string
	settingsWide          bool
	settingsOpen          map[string]*bool
	settingsScroll        ui.ScrollState
	settingsStackScroll   ui.ScrollState
	clearHistoryOpen      bool
	menu                  uikit.ContextMenu
	menuTransformsLoading bool
	readingViewSettings   bool
	viewSettingsDirty     bool
	viewSettingsRevision  uint64
	pendingSettings       map[string]string
	cardMediaRevision     uint64
	resetOpen             bool
	privacyKindsOpen      bool
	privacyCustomOpen     bool
	focusPrivacyRules     bool
	sourceExclusions      nativePrivacyTextDraft
	customPrivacyRules    nativePrivacyTextDraft
	privacyTextTimer      *time.Timer
	privacyTextWrite      *nativePrivacyTextWrite
	privacyRules          nativePrivacyRules
	privacyDialog         *nativePrivacyDialog
	shortcut              *nativeShortcutForm
	savingShortcut        bool
	shortcutErrKey        string
	shortcutErrText       string
	queueCount            nativeQueueCount
	queueCountVisible     bool
	applications          nativeApplicationCatalog
	profile               nativeProfileSettings
	buildDetailsOpen      bool
	updater               nativeUpdater
	backup                *native.BackupDialog
	surfaceOpacityDraft   *int
	fontChoices           *nativeFontChoices
	fontsFailed           bool
	readingFonts          bool
	capturing             bool
	clipboardImport       bool
	importingClipboard    bool
	captureError          string
	cli                   nativeCLISettings
	reading               bool
	historyNeedsLoad      bool
	private               bool
	privateUntil          *int64
	pinned                bool
	failed                bool
	mutating              bool
	notice                string
	keyboard              bool
	focusList             bool
	previewSelection      int64
	hover                 nativeHoverPreview
	tags                  *nativeTagEditor
	tagCatalog            nativeTagCatalog
	tagSuggestions        nativeTagSuggestions
	fileGesture           nativeFileGesture
	pinFocus              nativePinSource
	login                 nativeLoginState
	restartingAdmin       bool
	adminRestartFailed    bool
	tagLibrary            *nativeTagLibrary
	editor                *native.EntryEditor
	transformKinds        []protocol.ToolTransformKind
	qr                    *native.QRDialog
}

func (n *nativeMain) stopSession() { n.retireSession(false) }

func (n *nativeMain) retireSession(keepView bool) {
	if n.stop != nil {
		n.stop()
		n.stop = nil
	}
	n.session = nil
	n.stopRead = nil
	n.cancelSearchTimer()
	n.history.Reset(protocol.RuntimeState{}, history.Filter{})
	n.cardMedia = nativeVisibleCache[nativeCardKey, nativeCardMedia]{}
	n.ocrJob, n.ocrEngineLoading = nativeOCRJob{}, false
	if !keepView {
		n.ocrEngine, n.ocrEngineFailed = nil, false
	}
	n.cardTagColors, n.readingTagColors = nil, false
	n.reading, n.failed, n.mutating = false, false, n.profile.moving || n.profile.restartPending || n.winV.changing || n.restartingAdmin
	n.historyNeedsLoad = false
	n.keyboard, n.focusList = false, false
	if !keepView {
		n.private, n.privateUntil = false, nil
		n.notice = ""
		n.temporarySearch = false
	}
	n.searchWheel, n.towardsTop = 0, time.Time{}
	n.capturing, n.captureError = false, ""
	n.profile.reading = false
	n.resetOpen = false
	n.clearHistoryOpen = false
	n.menuTransformsLoading, n.readingViewSettings = false, false
	n.viewSettingsDirty = false
	if !keepView {
		n.pendingSettings = nil
	}
	n.appearanceBusy = false
	if keepView {
		// Settings are still mounted. The backdrop and other snapshots are
		// bound to the previous privacy epoch, but the slider draft is local.
		backgroundDraft := n.background.opacityDraft
		n.clearBackground()
		n.background.opacityDraft = backgroundDraft
	} else {
		n.resetOpacityPreviews()
		n.background.pause()
	}
	n.tags = nil
	n.closeEntryEditor()
	n.closeQR()
	n.closeBackup()
	n.closePrivacyDialog()
	n.cancelShortcut()
	n.savingShortcut = false
	n.shortcutErrKey, n.shortcutErrText = "", ""
	if !n.winV.changing {
		n.winV = nativeWinVState{}
	}
	n.queueCount = nativeQueueCount{}
	if keepView {
		n.privacyRules = nativePrivacyRules{height: n.privacyRules.height}
	} else {
		n.privacyRules = nativePrivacyRules{}
	}
	if tags := n.tagLibrary; tags != nil {
		// Navigation outlives a hidden window, while confirmations, selection
		// and revealed contents are bound to the retired session.
		n.tagLibrary = &nativeTagLibrary{
			selected: tags.selected, query: tags.query, sort: tags.sort, nameQuery: tags.nameQuery, selectInitial: tags.selectInitial,
			railCollapsed: tags.railCollapsed,
		}
	}
	n.tagCatalog = nativeTagCatalog{}
	n.tagSuggestions = nativeTagSuggestions{}
	n.fileGesture = nativeFileGesture{}
	n.pinFocus = nativePinSource{}
	if n.login.pending {
		n.login = nativeLoginState{}
	}
	if keepView && n.emoji != nil {
		panel := n.emoji
		// Character catalogs are public. Favorites contain profile paths and
		// thumbnails and must be loaded again under the new privacy epoch.
		n.emoji = &nativeEmojiPanel{query: panel.query, visibleTab: panel.visibleTab, results: panel.results}
	} else {
		n.emoji = nil
	}
	n.resetPreviewSelection()
}

func (n *nativeMain) prepare(request uint64) {
	n.startPresentation(request, false)
}

func (n *nativeMain) refreshPrivacyPresentation(next protocol.RuntimeState) {
	current := n.history.State()
	if current.ServiceInstanceId == next.ServiceInstanceId && current.PrivacyEpoch == next.PrivacyEpoch {
		return
	}
	n.cardThumbnails = nativeCardThumbnails{}
	sameProfile := current.ServiceInstanceId != "" && current.ServiceInstanceId == next.ServiceInstanceId
	if !sameProfile {
		n.clearBackground()
	}
	n.startPresentation(n.resume, sameProfile)
}

func (n *nativeMain) startPresentation(request uint64, keepView bool) {
	if n.profile.moving || n.profile.restartPending {
		return
	}
	n.retireSession(keepView)
	session, cancel := context.WithCancel(context.Background())
	n.session, n.stop, n.resume = session, cancel, request
	n.reading = true
	go n.open(session, keepView)
}

func (n *nativeMain) open(session context.Context, keepView bool) {
	for session.Err() == nil {
		read, cancel := context.WithTimeout(session, 4*time.Second)
		status, err := n.library.Status(read)
		var settings map[string]string
		if err == nil {
			settings, err = n.library.reader().PreferenceValues(read, status.State)
		}
		if err == nil {
			var canImport bool
			if platform.NativeWayland() && status.CaptureUnavailableReason != nil && *status.CaptureUnavailableReason == "native_listener_unavailable" {
				var capabilities protocol.CapabilityReport
				if n.library.owner.DesktopCall(read, protocol.MethodCapabilities, protocol.EmptyParams{}, "CapabilityReport", &capabilities) == nil {
					canImport = slices.Contains(capabilities.Methods, "desktop.clipboard.import.begin")
				}
			}
			cancel()
			n.update(session, func() {
				// A policy write can publish its new epoch before it sends
				// the acknowledgement. Resolve pending controls directly
				// from the newly authorized preferences.
				n.pendingSettings = nil
				if n.preferences == nil {
					n.configured(settings)
				} else {
					n.applyViewSettings(settings)
				}
				n.private = status.Privacy.Active
				n.clipboardImport, n.importingClipboard = canImport, false
				n.privateUntil = status.Privacy.ExpiresAtMs
				n.history.Reset(status.State, n.historyFilter())
				if n.private || !n.cardThumbnails.matches(status.State) {
					n.cardThumbnails = nativeCardThumbnails{}
				}
				if n.resume != 0 && n.shell.lifecycle.TakeReposition(n.resume) {
					if settings["app.follow_mouse"] != "false" {
						placeWindowAtCursor(n.window)
					}
				}
				n.loadBackground()
				if !keepView {
					n.list.Reset()
				}
				n.loadPage()
				go n.watch(session, status.State.EventSequence)
			})
			return
		}
		cancel()
		// A resident can wake the process while the Host is still opening
		// its profile. Keep the pending show request until the first page.
		timer := time.NewTimer(220 * time.Millisecond)
		select {
		case <-timer.C:
		case <-session.Done():
			timer.Stop()
			return
		}
	}
}

func (n *nativeMain) colorMode(settings map[string]string) string {
	if mode := settings["app.color_mode"]; mode == "light" || mode == "dark" {
		return mode
	}
	if n.systemDark {
		return "dark"
	}
	return "light"
}

func (n *nativeMain) configured(settings map[string]string) {
	themeName := settings["app.theme"]
	if themeName == "" {
		themeName = model.DefaultBuiltinTheme
	}
	mode := n.colorMode(settings)
	previous := n.preferences
	oldBase := n.themeBase()
	if previous == nil || themeName != n.theme || settings["app.custom_themes"] != previous["app.custom_themes"] {
		n.configureThemes(themeName, settings["app.custom_themes"])
	}
	modeChanged := mode != n.mode
	border := settings["app.show_app_border"] != "false"
	borderChanged := border != (previous["app.show_app_border"] != "false")
	language := mainLanguage(settings["app.language"])
	languageChanged := n.preferences == nil || n.language() != language
	n.preferences, n.theme, n.mode = settings, themeName, mode
	if previous == nil || settings[protocol.SettingUpdateChannel] != previous[protocol.SettingUpdateChannel] ||
		settings[protocol.SettingUpdateAutoCheck] != previous[protocol.SettingUpdateAutoCheck] {
		n.configureUpdater(settings[protocol.SettingUpdateChannel], settings[protocol.SettingUpdateAutoCheck] == "true")
	}
	if n.window != nil && languageChanged {
		mygo.App.SetLocale(model.NativeLocale(string(language)))
	}
	// X11 starts with a transparent native backing color. Subsequent
	// changes to the theme and border are painted by the existing view.
	if n.window != nil {
		switch {
		case previous == nil:
			n.applyAppearance()
		case runtime.GOOS == "windows" && (modeChanged || model.BuiltinWindowsBackdrop(oldBase) != model.BuiltinWindowsBackdrop(n.themeBase())):
			if err := updateWindowAppearance(n.window, oldBase, n.themeBase(), n.mode, border); err != nil {
				log.Printf("Native window appearance: %v", err)
			}
		case runtime.GOOS == "windows" && borderChanged:
			if err := applyWindowBorder(n.window, n.themeBase(), border); err != nil {
				log.Printf("Native window border: %v", err)
			}
		}
	}
	if n.showEmoji && settings["app.emoji_panel_enabled"] != "true" {
		n.showEmoji = false
		if n.historyNeedsLoad && !n.showSettings {
			n.loadPage()
		}
	}
	if n.shell != nil && n.window != nil && (previous == nil || settings["app.edge_docking"] != previous["app.edge_docking"]) {
		n.shell.dock.configure(settings["app.edge_docking"] == "true")
	}
	if previous == nil || settings["app.window_pinned"] != previous["app.window_pinned"] {
		n.syncWindowPin()
	}
}

func (n *nativeMain) syncWindowPin() {
	pinned := n.preferences["app.window_pinned"] == "true" || n.shell != nil && n.shell.dock.autoPinned
	if n.pinned != pinned {
		n.pinned = pinned
		if n.window != nil {
			n.window.SetAlwaysOnTop(pinned)
		}
	}
}

func (n *nativeMain) systemAppearanceChanged() {
	dark := mygo.Theme.IsDark()
	if dark == n.systemDark {
		return
	}
	n.systemDark = dark
	if n.theme == "" {
		return
	}
	mode := n.colorMode(n.preferences)
	if mode != n.mode {
		n.mode = mode
		n.appearanceMotionUntil = time.Now().Add(nativeAppearanceMotion)
		n.resetPreviewSelection()
		n.window.Invalidate()
	}
	if runtime.GOOS == "windows" {
		// Keep the native backdrop mounted when the system changes palettes.
		base := n.themeBase()
		if err := updateWindowAppearance(n.window, base, base, mode, n.preferences["app.show_app_border"] != "false"); err != nil {
			log.Printf("Native window appearance: %v", err)
		}
	}
}

func (n *nativeMain) applyAppearance() {
	if err := applyWindowAppearance(n.window, n.themeBase(), n.mode, n.preferences["app.show_app_border"] != "false"); err != nil {
		log.Printf("Native window appearance: %v", err)
	}
}

func (n *nativeMain) update(session context.Context, fn func()) {
	n.updateIfChanged(session, func() bool {
		fn()
		return true
	})
}

func (n *nativeMain) historyCovered() bool {
	return n.resume == 0 && (n.showSettings || n.showEmoji)
}

func (n *nativeMain) loadPage() {
	if n.session == nil || n.history.State().ServiceInstanceId == "" {
		return
	}
	n.cancelSearchTimer()
	n.cancelHistoryRead()
	n.historyNeedsLoad = n.historyCovered()
	if n.historyNeedsLoad {
		// Keep event and authorization state current while the rows are hidden.
		// Closing the covering panel will read only the latest history revision.
		n.reading, n.failed = false, false
		return
	}
	if n.history.Filter().Sort != "" && n.history.Filter().Tag == "" {
		n.reading, n.failed = false, false
		n.revealWhenReady()
		return
	}
	request := n.history.Request()
	reader := historyhost.BindReader(n.library.reader())
	session := n.session
	read, cancel := context.WithTimeout(session, 4*time.Second)
	n.stopRead, n.reading, n.failed = cancel, true, false
	go func() {
		defer cancel()
		page, err := history.ReadRange(read, request, reader)
		n.updateIfChanged(session, func() bool {
			return n.finishHistoryRead(request, page, err)
		})
	}()
}

func (n *nativeMain) cancelHistoryRead() {
	if n.stopRead != nil {
		n.history.InvalidateRead()
		n.stopRead()
		n.stopRead = nil
	}
}

func (n *nativeMain) finishHistoryRead(request history.Request, page history.Page, err error) bool {
	if !n.history.Accepts(request) {
		return false
	}
	n.stopRead = nil
	n.reading = false
	covered := n.historyCovered()
	if err != nil || !n.history.Apply(request, page) {
		if request.ReplacesRange() {
			n.history.Clear()
		}
		if covered {
			// Report or retry the read after returning to history.
			n.historyNeedsLoad = true
			return false
		}
		n.failed = true
		if n.resume != 0 && !n.window.IsVisible() {
			n.retryPending(n.session, n.history.Request())
		}
		return true
	}
	n.revealWhenReady()
	return !covered
}

func (n *nativeMain) retryPending(session context.Context, request history.Request) {
	time.AfterFunc(220*time.Millisecond, func() {
		n.update(session, func() {
			if n.resume != 0 && n.history.Accepts(request) && n.failed {
				n.loadPage()
			}
		})
	})
}

func (n *nativeMain) reveal(session context.Context, request uint64, state protocol.RuntimeState) {
	ctx, cancel := context.WithTimeout(session, 4*time.Second)
	defer cancel()
	ok, _ := n.shell.completeResume(ctx, n.window, request, state.ServiceInstanceId, state.PrivacyEpoch)
	n.update(session, func() {
		if ok && n.resume == request {
			n.resume = 0
		}
	})
}

func (n *nativeMain) revealWhenReady() {
	if n.resume != 0 && !n.reading && !n.failed && n.background.pending == nil {
		go n.reveal(n.session, n.resume, n.history.State())
	}
}

func (n *nativeMain) watch(session context.Context, cursor uint64) {
	for session.Err() == nil {
		// Finish the bounded read when a view refresh retires its presentation.
		// Interrupting the transport here would also retire the original paste target.
		read, cancel := context.WithTimeout(context.WithoutCancel(session), 5*time.Second)
		events, err := n.actions.Changes(read, &cursor)
		cancel()
		if session.Err() != nil {
			return
		}
		if err != nil {
			// Re-authorize history after an interrupted subscription while
			// keeping the current settings section and its local edits.
			n.update(session, func() { n.startPresentation(n.resume, n.historyCovered()) })
			return
		}
		cursor = events.State.EventSequence
		if len(events.Events) > 0 || events.ResyncRequired {
			n.updateIfChanged(session, func() bool { return n.applyEvents(events) })
		}
	}
}

func (n *nativeMain) applyEvents(events protocol.EventsResult) bool {
	current, next := n.history.State(), events.State
	reset := false
	for _, event := range events.Events {
		if event.Event == protocol.EventKindServiceStateChanged && event.Data.Status != nil && *event.Data.Status == "application_settings_reset" {
			reset = true
			break
		}
	}
	if reset {
		n.sourceExclusions, n.customPrivacyRules = nativePrivacyTextDraft{}, nativePrivacyTextDraft{}
		n.mutating, n.resetOpen = false, false
		n.resetOpacityPreviews()
	}
	if current.ServiceInstanceId != next.ServiceInstanceId || current.PrivacyEpoch != next.PrivacyEpoch {
		n.refreshPrivacyPresentation(next)
		return true
	}
	changed := reset
	settingsChanged := reset || events.ResyncRequired
	if events.ResyncRequired {
		changed = changed || n.queueCountVisible && (n.queueCount.known || n.queueCount.failed || n.queueCount.clearFailed)
		n.queueCount = nativeQueueCount{events: n.queueCount.events + 1, reading: n.queueCount.reading, clearing: n.queueCount.clearing}
	}
	for _, event := range events.Events {
		if dialog := n.privacyDialog; dialog != nil && dialog.params.Id != nil &&
			(event.Event == protocol.EventKindHistoryReset ||
				(event.Event == protocol.EventKindEntryUpdated || event.Event == protocol.EventKindEntryDeleted) &&
					event.Data.EntryId != nil && *event.Data.EntryId == *dialog.params.Id) {
			n.closePrivacyDialog()
			changed = true
		}
		if event.Event == protocol.EventKindEntryUpdated && event.Data.EntryId != nil &&
			*event.Data.EntryId == n.ocrJob.id && n.ocrJob.status != "processing" {
			n.ocrJob = nativeOCRJob{}
			changed = true
		}
		if event.Event == protocol.EventKindHistoryReset {
			n.cardTagColors = nil
			n.tagColorRevision++
		}
		if event.Event == protocol.EventKindServiceStateChanged && event.Data.Status != nil {
			if n.queueCount.observe(*event.Data.Status) && n.queueCountVisible {
				changed = true
			}
			switch *event.Data.Status {
			case "view_settings_changed", "capture_settings_changed", "custom_themes_changed", "PrivacyHotkeyChanged":
				settingsChanged = true
			}
		}
	}
	if settingsChanged {
		n.refreshViewSettings()
	}
	if next.HistoryRevision != current.HistoryRevision {
		n.cardThumbnails = nativeCardThumbnails{}
		affected, canReflow := history.RefreshEntries(current, events)
		removed := history.DeletionEntries(current.HistoryRevision, events.Events)
		deletionOnly := len(removed) > 0
		var tagReveal map[nativeCardKey]bool
		if canReflow && deletionOnly {
			n.resetPreviewInteraction()
		} else {
			if tags := n.tagLibrary; deletionOnly && tags != nil && tags.revealGeneration == n.history.Generation() {
				tagReveal = tags.reveal
			}
			n.resetPreviewSelection()
		}
		if canReflow {
			generation := n.history.Generation()
			n.history.ApplyPinEvents(events.Events)
			n.history.Reflow(next, affected)
			if deletionOnly {
				n.retainTagViewAfterDeletion(generation, affected)
			}
		} else {
			n.history.Reset(next, n.history.Filter())
			if tagReveal != nil {
				// Fetch the remaining rows and authorize their details again
				// against the current epoch, keeping the user's tag view choice.
				for key := range tagReveal {
					if _, deleted := removed[key.id]; deleted {
						delete(tagReveal, key)
					}
				}
				n.tagLibrary.reveal, n.tagLibrary.revealGeneration = tagReveal, n.history.Generation()
			}
			if n.historyScroll.Y <= 0 {
				n.list.Reset()
			}
		}
		n.invalidateCardMedia(affected)
		n.tagCatalog.invalidate()
		covered := n.historyCovered()
		changed = changed || !covered
		if covered || n.searchTimer == nil {
			n.loadPage()
		}
	}
	return changed
}

func (n *nativeMain) editQuery(composing bool) {
	filter := n.historyFilter()
	if n.session == nil || n.history.State().ServiceInstanceId == "" || composing || filter == n.history.Filter() {
		return
	}
	previous := n.history.Filter()
	n.resetPreviewSelection()
	n.history.Reset(n.history.State(), filter)
	n.list.Reset()
	n.cancelSearchTimer()
	n.cancelHistoryRead()
	// Type and sort changes take effect immediately. Text edits wait for the
	// same quiet period as WebView, and prior results cannot be activated.
	changingTagPane := n.tagLibrary != nil && (previous.Sort != filter.Sort || previous.Tag != filter.Tag)
	if changingTagPane || previous.Kind != filter.Kind || strings.TrimSpace(n.historyQuery()) == "" {
		n.loadPage()
		return
	}
	n.reading, n.failed = true, false
	session := n.session
	var timer *time.Timer
	timer = time.AfterFunc(300*time.Millisecond, func() {
		n.update(session, func() {
			if n.searchTimer == timer {
				n.loadPage()
			}
		})
	})
	n.searchTimer = timer
}

func (n *nativeMain) cancelSearchTimer() {
	if n.searchTimer != nil {
		n.searchTimer.Stop()
		n.searchTimer = nil
	}
}

func (n *nativeMain) historyFilter() history.Filter {
	if tags := n.tagLibrary; tags != nil {
		query := strings.TrimSpace(tags.query)
		// The Host limits a tag-content search to 256 characters.
		if utf8.RuneCountInString(query) > 256 {
			query = string([]rune(query)[:256])
		}
		return history.Filter{Query: query, Tag: tags.selected, Sort: tags.sort}
	}
	query := strings.TrimSpace(n.query)
	if tag, ok := searchTagName(query); ok {
		return history.Filter{Tag: tag, Kind: n.kind, Sort: "pinned"}
	}
	return history.Filter{Query: query, Kind: n.kind}
}

func searchTagName(query string) (string, bool) {
	prefix, tag, found := strings.Cut(strings.TrimSpace(query), ":")
	return strings.TrimSpace(tag), found && strings.EqualFold(prefix, "tag")
}

func (n *nativeMain) resetPreviewSelection() {
	n.clearProtectedRows()
	n.resetPreviewInteraction()
}

func (n *nativeMain) resetPreviewInteraction() {
	n.menu.Close()
	n.closeOCRPreview()
	n.keyboard = false
	n.previewSelection = 0
	n.hover.reset()
	n.closePreview()
}
