package main

import (
	"context"
	"log"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/backgroundfiles"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/charactersend"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/clipboardimport"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/clitools"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/defaultapps"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/disclosure"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/history"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/historyhost"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/ocr"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/pastequeue"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/preferences"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/preview"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/privacysession"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/privacytexts"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/profilemove"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/screencapture"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/shortcutsettings"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/taglibrary"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/themefiles"
	updates "github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/updater"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/winv"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/internal/desktop/application"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/internal/desktop/native"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/internal/desktop/platform"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/internal/model"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/controls"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/desktop"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/patterns"
)

// All state below belongs to the main event thread. Reads stay on worker
// goroutines and carry a presentation context and a snapshot ticket.
type nativeMain struct {
	pasteOptions        string
	pasteProbe          uint64
	macPaste            macPasteState
	resetMacPasteAccess func(context.Context) error
	system              *application.SystemSettings
	winV                winv.Controller
	window              *mygo.Window
	shell               *DesktopShell
	library             *Library
	actions             *History
	preview             *Preview

	session                 context.Context
	stop                    context.CancelFunc
	resume                  uint64
	revealing               bool
	history                 history.Controller
	cardScale               uint16
	cardCapacity            *ui.Signal[uint64]
	cardMedia               preview.Cache[nativeCardKey, nativeCardMedia]
	cardIcons               nativeCardIcons
	cardThumbnails          nativeCardThumbnails
	ocr                     ocr.Controller
	ocrEngine               *protocol.OcrEngineInfo
	ocrEngineLoading        bool
	ocrEngineFailed         bool
	disclosure              disclosure.Controller[*nativeProtectedBody]
	pendingDisclosure       *disclosureFocus
	cardTagColors           map[string]string
	readingTagColors        bool
	tagColorRevision        uint64
	list                    patterns.VirtualListState
	historyScroll           *ui.ScrollState
	resetScrollOnRead       bool
	presentation            *nativePresentation
	searchWheel             float32
	towardsTop              time.Time
	preferences             map[string]string
	query, kind             string
	searchBindings          *clipboardSearchBindings
	theme, mode             string
	importedThemes          []protocol.DesktopThemePackage
	importedTheme           *nativeTheme
	materialInfo            *ui.Memo[desktop.MaterialReport]
	activating              *stagedTheme
	gridColumns             int
	historyAnchor           int64
	historyAnchorGeneration uint64
	gridHadFocus            bool
	builtinRecipe           nativeBuiltinRecipe
	backgroundFiles         backgroundfiles.Controller
	themeFiles              themefiles.Controller
	themePreview            *nativeThemeFilePreview
	characterSend           charactersend.Controller
	appearanceMotionUntil   time.Time
	appearanceRevision      uint64
	historyLayoutRevision   uint64
	shownHistoryLayout      uint64
	background              nativeBackground
	systemDark              bool
	windows11               bool
	focusSearch             bool
	searchOnResume          uint64
	temporarySearch         bool
	showSettings            bool
	showEmoji               bool
	emoji                   *nativeEmojiPanel
	settingsSection         string
	settingsWide            bool
	settingsOpen            map[string]*ui.Signal[bool]
	settingsScroll          *ui.ScrollState
	settingsStackScroll     *ui.ScrollState
	settingsUI              *nativeSettingsView
	menu                    controls.MenuState
	entryContext            *nativeEntryMenu
	menuTransformsLoading   bool
	menuTransformsVersion   *ui.Signal[uint64]
	preferenceController    preferences.Controller
	privacyKindsOpen        bool
	privacyCustomOpen       bool
	focusPrivacyRules       bool
	sourceExclusions        privacytexts.Draft
	macSourceRules          bool
	customPrivacyRules      privacytexts.Draft
	privacyTextTimer        *time.Timer
	privacyTextWrite        *privacytexts.Write
	privacyRules            nativePrivacyRules
	privacyDialog           *nativePrivacyDialog
	shortcut                *nativeShortcutForm
	shortcutSave            shortcutsettings.Controller
	shortcutErrKey          string
	shortcutErrText         string
	shortcutBindings        map[string]string
	shortcutRegistered      func(setting, chord string) bool
	queueCount              pastequeue.Controller
	queueCountVisible       bool
	waylandPlatform         *application.PlatformReport
	waylandPlatformReady    bool
	applications            defaultapps.Catalog
	profile                 profilemove.Controller
	buildDetailsOpen        bool
	updater                 updates.Controller
	updateNotesOpen         bool
	backup                  *native.BackupDialog
	surfaceOpacityDraft     *int
	fontChoices             *nativeFontChoices
	fontsFailed             bool
	readingFonts            bool
	screenshot              screencapture.SettingsCapture
	clipboardImport         bool
	clipboardMonitoring     bool
	gnomeSetup              nativeGnomeSetup
	clipboardImporter       clipboardimport.Controller
	screenshotCapability    nativeScreenshotCapability
	cli                     clitools.Controller
	private                 bool
	privateUntil            *int64
	privacySession          privacysession.Controller
	pinned                  bool
	mutating                bool
	notice                  string
	keyboard                bool
	focusList               bool
	previewSelection        int64
	hover                   nativeHoverPreview
	tags                    *nativeTagEditor
	tagCatalog              taglibrary.Catalog
	tagSuggestions          nativeTagSuggestions
	fileGesture             nativeFileGesture
	pinFocus                nativePinSource
	login                   nativeLoginState
	restartingAdmin         bool
	adminRestartFailed      bool
	tagLibrary              *nativeTagLibrary
	editor                  *native.EntryEditor
	transformKinds          []protocol.ToolTransformKind
	qr                      *native.QRDialog
	qrZoom                  *qrZoomBounds
}

func (n *nativeMain) pauseTheme(paused bool) {
	if t := n.importedTheme; t != nil {
		t.asleep.Store(paused)
	}
}
func (n *nativeMain) stopSession() { n.pauseTheme(true); n.retireSession(false) }

func (n *nativeMain) retireSession(keepView bool) {
	n.cancelNativeFileDrag()
	if n.stop != nil {
		n.stop()
		n.stop = nil
	}
	n.session = nil
	n.revealing = false
	n.pasteProbe++
	n.macPaste.access = macPasteUnchecked
	n.macPaste.scroll = false
	n.macSourceRules = false
	n.gnomeSetup.confirming = false
	n.privacySession.Retire()
	n.history.Retire()
	n.resetScrollOnRead = false
	n.cardIcons.cache.Invalidate(nil)
	n.cardIcons = nativeCardIcons{}
	n.cardCapacity = nil
	n.cardMedia.Invalidate(nil)
	n.cardMedia = preview.Cache[nativeCardKey, nativeCardMedia]{}
	n.ocr.Reset()
	n.ocrEngineLoading = false
	if !keepView {
		n.ocrEngine, n.ocrEngineFailed = nil, false
		n.applications.Retire()
	}
	n.cardTagColors, n.readingTagColors = nil, false
	n.mutating = n.profile.Locked() || n.winV.Changing() || n.restartingAdmin
	n.keyboard, n.focusList = false, false
	if !keepView {
		n.private, n.privateUntil = false, nil
		n.notice = ""
		n.temporarySearch = false
		n.searchOnResume = 0
	}
	n.searchWheel, n.towardsTop = 0, time.Time{}
	n.screenshot.Retire()
	n.screenshotCapability = nativeScreenshotUnchecked
	n.profile.Retire()
	n.menuTransformsLoading = false
	n.preferenceController.Retire(keepView)
	n.clipboardImporter.Retire()
	n.backgroundFiles.Cancel()
	n.themeFiles.Retire()
	n.themePreview = nil
	n.characterSend.Retire()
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
	n.shortcutSave.Retire()
	n.shortcutErrKey, n.shortcutErrText = "", ""
	n.winV.RetirePresentation()
	n.queueCount = pastequeue.Controller{}
	n.privacyRules.Retire()
	if keepView && n.settingsPaneVisible("privacy") {
		// An epoch event can arrive before the removal acknowledgement.
		// Unmount stale rows now and re-read only after fresh authorization.
		n.privacyRules.publish()
	}
	if !keepView {
		n.privacyRules.height = 0
	}
	if tags := n.tagLibrary; tags != nil {
		// Navigation outlives a hidden window, while confirmations, selection
		// and revealed contents are bound to the retired session.
		n.tagLibrary = &nativeTagLibrary{
			Navigation: tags.Navigation, nameQuery: tags.nameQuery,
			railCollapsed: tags.railCollapsed,
		}
	}
	n.tagCatalog.Retire()
	n.tagSuggestions.retire()
	n.syncClipboardSearch()
	n.fileGesture = nativeFileGesture{}
	n.pinFocus = nativePinSource{}
	if n.login.pending {
		n.login = nativeLoginState{}
	}
	n.retireEmojiPanel(keepView)
	n.resetPreviewSelection()
	n.syncNativeView()
	n.syncHistoryView()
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
	if n.profile.Locked() {
		return
	}
	n.retireSession(keepView)
	n.pauseTheme(false)
	session, cancel := context.WithCancel(context.Background())
	n.session, n.stop, n.resume = session, cancel, request
	n.history.StartLoading()
	n.syncNativeView()
	n.syncHistoryView()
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
				n.preferenceController.Retire(false)
				if n.preferences == nil {
					n.configured(settings)
				} else {
					n.applyViewSettings(settings)
				}
				n.private = status.Privacy.Active
				if n.shell != nil {
					n.shell.showActionFailure(n)
				}
				n.clipboardImport = canImport
				n.clipboardMonitoring = status.CaptureOwner
				if n.gnomeSetup.state == "" || n.clipboardMonitoring || n.gnomeSetup.state == "enabled" {
					n.refreshGnomeSetup()
				}
				n.privateUntil = status.Privacy.ExpiresAtMs
				n.history.Reset(status.State, n.historyFilter())
				if n.settingsPaneVisible("privacy") && !n.privacyRules.View().Started {
					n.loadPrivacyRules()
				}
				if runtime.GOOS == "darwin" {
					n.checkMacSourceRules()
				}
				n.profile.Bind(status.State.ServiceInstanceId)
				if n.private || !n.cardThumbnails.matches(status.State) {
					n.cardThumbnails = nativeCardThumbnails{}
				}
				if !platform.NativeWayland() && n.resume != 0 && n.shell.lifecycle.TakeReposition(n.resume) {
					if settings["app.follow_mouse"] != "false" {
						placeWindowAtCursor(n.window)
					}
				}
				n.loadBackground()
				if !keepView {
					n.list.Reset()
				}
				n.loadPage()
				if n.showSettings || n.macPaste.afterUpdate {
					n.refreshPasteOptions()
				}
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
	// A status read started before the profile arrived must not overwrite a
	// restored takeover, or leave a confirmation bound to old shortcuts.
	if !n.winV.Changing() && (settings[winv.Setting] != previous[winv.Setting] || settings[mainShortcutSetting] != previous[mainShortcutSetting]) {
		n.winV.RetirePresentation()
	}
	oldFrame := n.windowFrame()
	if previous == nil || themeName != n.theme || settings["app.custom_themes"] != previous["app.custom_themes"] ||
		settings["app.portable_themes"] != previous["app.portable_themes"] || settings["app.native_themes"] != previous["app.native_themes"] {
		n.configureThemes(themeName, settings["app.custom_themes"], settings["app.portable_themes"], settings["app.native_themes"])
	}
	modeChanged := mode != n.mode
	border := settings["app.show_app_border"] != "false"
	borderChanged := border != (previous["app.show_app_border"] != "false")
	language := mainLanguage(settings["app.language"])
	languageChanged := n.preferences == nil || n.language() != language
	n.preferences, n.theme, n.mode = settings, themeName, mode
	if n.shell != nil && n.shell.nativeSettingsChanged != nil {
		n.shell.nativeSettingsChanged(settings)
	}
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
		frame := n.windowFrame()
		switch {
		case previous == nil || runtime.GOOS == "darwin" && (modeChanged || !oldFrame.SameGeometry(frame) || borderChanged):
			n.applyAppearance()
		case runtime.GOOS == "windows" && (modeChanged || !oldFrame.SameGeometry(frame)):
			if err := updateWindowAppearance(n.window, oldFrame, frame, n.mode, border); err != nil {
				log.Printf("Native window appearance: %v", err)
			}
		case runtime.GOOS == "windows" && borderChanged:
			if err := applyWindowBorder(n.window, frame.Kind, border); err != nil {
				log.Printf("Native window border: %v", err)
			}
		}
	}
	if n.showEmoji && settings["app.emoji_panel_enabled"] != "true" {
		n.showEmoji = false
		if n.history.Deferred() && !n.showSettings {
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
	n.requestSystemAppearance(mygo.Theme.IsDark())
}

// A system notification may arrive in the middle of an IME transaction.
// Coalesce it until the view can safely apply the host layout. Keep the
// committed mode stable across unrelated snapshot and settings updates.
func (n *nativeMain) requestSystemAppearance(dark bool) {
	if n.presentation == nil {
		n.systemDark = dark
		return
	}
	if dark == n.systemDark {
		n.presentation.pendingDark.Set(nil)
		return
	}
	n.presentation.pendingDark.Set(&dark)
	if n.window != nil {
		n.window.Invalidate()
	}
}

func (n *nativeMain) applySystemAppearance(dark bool) {
	if dark == n.systemDark {
		return
	}
	n.systemDark = dark
	if n.theme == "" {
		return
	}
	mode := n.colorMode(n.preferences)
	previous := n.windowFrame()
	if mode != n.mode {
		n.mode = mode
		n.appearanceMotionUntil = time.Now().Add(nativeAppearanceMotion)
		n.resetPreviewSelection()
		n.syncNativeAppearance()
	}
	if n.window != nil && (runtime.GOOS == "windows" || runtime.GOOS == "darwin") {
		// A palette change can also change the recipe's window radius.
		if err := updateWindowAppearance(n.window, previous, n.windowFrame(), mode, n.preferences["app.show_app_border"] != "false"); err != nil {
			log.Printf("Native window appearance: %v", err)
		}
	}
}

func (n *nativeMain) applyAppearance() {
	if err := applyWindowAppearance(n.window, n.windowFrame(), n.mode, n.preferences["app.show_app_border"] != "false"); err != nil {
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
	session := n.session
	read, request, started := n.history.BeginRead(session, n.historyCovered())
	if !started {
		if !n.history.Deferred() {
			n.revealWhenReady()
		}
		return
	}
	reader := historyhost.BindReader(n.library.reader())
	n.syncHistoryView()
	go func() {
		page, err := history.ReadRange(read, request, reader)
		n.updateIfChanged(session, func() bool {
			return n.finishHistoryRead(request, page, err)
		})
	}()
}

func (n *nativeMain) finishHistoryRead(request history.Request, page history.Page, err error) bool {
	covered := n.historyCovered()
	switch n.history.Finish(request, page, err, covered) {
	case history.ReadCommitted:
		if n.resetScrollOnRead && request.Offset() == 0 && !request.ReplacesRange() {
			// The loading frame can consume the earlier reset before the
			// viewport receives the first rows for the new filter.
			n.list.Reset()
			n.resetScrollOnRead = false
		}
		n.syncHistoryView()
		n.revealWhenReady()
		return !covered
	case history.ReadFailed:
		n.syncHistoryView()
		if n.resume != 0 && !n.window.IsVisible() {
			n.retryPending(n.session, n.history.Request())
		}
		return true
	default:
		return false
	}
}

func (n *nativeMain) retryPending(session context.Context, request history.Request) {
	time.AfterFunc(220*time.Millisecond, func() {
		n.update(session, func() {
			if n.resume != 0 && n.history.Accepts(request) && n.history.Failed() {
				n.loadPage()
			}
		})
	})
}

func (n *nativeMain) reveal(session context.Context, request uint64, state protocol.RuntimeState, followPointer bool) {
	ctx, cancel := context.WithTimeout(session, 4*time.Second)
	defer cancel()
	ok, err := n.shell.completeResume(ctx, n.window, request, state.ServiceInstanceId, state.PrivacyEpoch, followPointer)
	n.update(session, func() {
		if n.resume != request {
			return
		}
		n.revealing = false
		if ok {
			n.resume = 0
			n.finishSearchResume(request)
		} else if n.shell.lifecycle.PendingResume() == request {
			if err == errResumeStateChanged {
				// A policy change won the race with the last page. Discard
				// that page and authorize a new one for the same wake.
				n.startPresentation(request, true)
				return
			}
			if err != nil {
				n.shell.diagnostics.record("resume-health-unavailable", 0, err)
			}
			n.shell.lifecycle.CancelResume()
			n.resume = 0
			if !n.window.IsVisible() {
				n.shell.dock.history.target.Invalidate()
				n.shell.enterMainIdle(n.window, n.stopSession)
			}
		}
	})
}

func (n *nativeMain) revealWhenReady() {
	if n.resume != 0 && !n.revealing && !n.history.Reading() && !n.history.Failed() && n.background.pending == nil {
		n.revealing = true
		go n.reveal(n.session, n.resume, n.history.State(), n.settingEnabled("app.follow_mouse", true))
	}
}

func (n *nativeMain) watch(session context.Context, cursor uint64) {
	err := historyhost.Watch(session, cursor, n.actions.Changes, func(events protocol.EventsResult) {
		n.updateIfChanged(session, func() bool { return n.applyEvents(events) })
	})
	if err != nil {
		// Re-authorize history after an interrupted subscription while
		// keeping the current settings section and its local edits.
		n.update(session, func() { n.startPresentation(n.resume, n.historyCovered()) })
	}
}

func (n *nativeMain) applyEvents(events protocol.EventsResult) bool {
	reset := false
	for _, event := range events.Events {
		if event.Event == protocol.EventKindServiceStateChanged && event.Data.Status != nil && *event.Data.Status == "application_settings_reset" {
			reset = true
			break
		}
	}
	if reset {
		n.sourceExclusions, n.customPrivacyRules = privacytexts.Draft{}, privacytexts.Draft{}
		n.mutating = false
		n.preferenceController.ResetApplied()
		n.resetOpacityPreviews()
	}
	historyUpdate := n.history.ApplyEvents(events)
	if historyUpdate.SessionChanged {
		n.refreshPrivacyPresentation(events.State)
		return true
	}
	n.queueCount.Bind(n.history.State())
	changed := reset
	settingsChanged := reset || events.ResyncRequired
	if events.ResyncRequired {
		n.queueCount.Invalidate()
		changed = changed || n.queueCountVisible
		if n.privacyDialog != nil {
			n.closePrivacyDialog()
			changed = true
		}
	}
	for _, event := range events.Events {
		if dialog := n.privacyDialog; dialog != nil && dialog.confirmation.AffectedBy(event) {
			n.closePrivacyDialog()
			changed = true
		}
		if event.Data.EntryId != nil && (event.Event == protocol.EventKindEntryUpdated || event.Event == protocol.EventKindEntryDeleted) {
			changed = n.ocr.EntryChanged(*event.Data.EntryId, event.Event == protocol.EventKindEntryDeleted) || changed
		}
		if event.Event == protocol.EventKindHistoryReset {
			n.cardTagColors = nil
			n.tagColorRevision++
			n.tagSuggestionColorsChanged()
		}
		if event.Event == protocol.EventKindServiceStateChanged && event.Data.Status != nil {
			if n.queueCount.Observe(*event.Data.Status) && n.queueCountVisible {
				changed = true
			}
			switch *event.Data.Status {
			case "clipboard_monitor_active", "clipboard_monitor_inactive":
				active := *event.Data.Status == "clipboard_monitor_active"
				canImport := platform.NativeWayland() && !active
				if canImport != n.clipboardImport || active != n.clipboardMonitoring {
					n.clipboardMonitoring = active
					n.clipboardImporter.Retire()
					n.clipboardImport = canImport
					n.refreshGnomeSetup()
					changed = true
				}
			case "view_settings_changed", "capture_settings_changed", "custom_themes_changed", "PrivacyHotkeyChanged":
				settingsChanged = true
			}
		}
	}
	if settingsChanged {
		n.refreshViewSettings()
	}
	if historyUpdate.HistoryChanged {
		n.cardThumbnails = nativeCardThumbnails{}
		deletionOnly := len(historyUpdate.Removed) > 0
		if historyUpdate.RetainedRange && deletionOnly {
			n.resetPreviewInteraction()
			n.retainTagViewAfterDeletion(historyUpdate.PreviousGeneration, historyUpdate.Affected)
		} else {
			var batch *disclosure.Batch
			if deletionOnly && n.tagLibrary != nil {
				batch = n.disclosure.BatchAt(n.protectionScope(historyUpdate.PreviousGeneration))
			}
			n.resetPreviewSelection()
			n.disclosure.ContinueBatch(batch, n.protectionScope(n.history.Generation()), historyUpdate.Removed)
		}
		if !historyUpdate.RetainedRange && n.historyScrollY() <= 0 {
			n.list.Reset()
		}
		n.invalidateCardMedia(historyUpdate.Affected)
		n.tagCatalog.Invalidate()
		n.refreshTagSuggestions()
		n.syncHistoryView()
		covered := n.historyCovered()
		changed = changed || !covered
		if n.history.RefreshAfterEvent(covered) {
			n.loadPage()
		}
	}
	return changed
}

func (n *nativeMain) editQuery(composing bool) {
	session := n.session
	if session == nil {
		return
	}
	change := n.history.ChangeFilter(n.historyFilter(), n.historyQuery(), composing, n.tagLibrary != nil)
	if change == history.FilterUnchanged {
		return
	}
	n.resetPreviewSelection()
	n.resetScrollOnRead = true
	n.list.Reset()
	n.syncHistoryView()
	if change == history.FilterReadNow {
		n.loadPage()
		return
	}
	n.history.DebounceSearch(func(fn func()) { n.update(session, fn) }, n.loadPage)
}

func (n *nativeMain) historyFilter() history.Filter {
	if tags := n.tagLibrary; tags != nil {
		return tags.Filter()
	}
	query := strings.TrimSpace(n.query)
	if tag, ok := taglibrary.ParseTagQuery(query); ok {
		return history.Filter{Tag: tag, Kind: n.kind, Sort: "pinned"}
	}
	return history.Filter{Query: query, Kind: n.kind}
}

func (n *nativeMain) resetPreviewSelection() {
	n.clearProtectedRows()
	n.resetPreviewInteraction()
}

func (n *nativeMain) resetPreviewInteraction() {
	n.closeMenus()
	n.ocr.ClosePreview()
	n.keyboard = false
	n.previewSelection = 0
	n.hover.reset()
	n.closePreview()
}
