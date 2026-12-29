package main

import (
	"strconv"

	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/history"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/preferences"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/internal/desktop/native"
)

type nativePane uint8

const (
	paneHistory nativePane = iota
	paneSettings
	paneEmoji
	paneTags
)

type nativeWindowAppearance struct {
	base, theme, mode, font, monospace string
	language                           nativeLanguage
	revision                           uint64
}

type nativeWindowSurface struct {
	opacity, backgroundOpacity int
	bordered                   bool
	refract                    bool
	bitmap                     *ui.Bitmap
	scope                      historyScope
}

type nativeWindowChrome struct {
	pane                                                          nativePane
	pinned, lockPin, lockClear, locked, busy, showTags, showEmoji bool
}

type nativeWindowStatus struct {
	macPasteWarning                                         bool
	gnome                                                   nativeGnomeSetup
	notice                                                  string
	failed, private, canImport, importBusy, busy, connected bool
	sourcePaused, macSourceRules, sourceSaving              bool
}

type nativeWindowDialogs struct {
	clear           *history.ClearConfirmation
	reset           *preferences.Reset
	tags            *nativeTagEditor
	tagDialog       *nativeTagDialog
	entryDelete     *nativeTagEntryDeletion
	tagBatch        *nativeTagBatchConfirmation
	backup          *native.BackupDialog
	themePreview    *nativeThemeFilePreview
	editor          *native.EntryEditor
	qr              *native.QRDialog
	privacy         *nativePrivacyDialog
	restartExplorer bool
	gnomeConfirm    bool
	updateVersion   string
}

type nativePresentation struct {
	pendingDark      *ui.Signal[*bool]
	appearance       *ui.Signal[nativeWindowAppearance]
	surface          *ui.Signal[nativeWindowSurface]
	pane             *ui.Signal[nativePane]
	chrome           *ui.Signal[nativeWindowChrome]
	status           *ui.Signal[nativeWindowStatus]
	backgroundUpdate *ui.Signal[nativeBackgroundUpdate]
	dialogs          *ui.Signal[nativeWindowDialogs]
	history          *ui.Signal[uint64]
	historyLayout    *ui.Signal[uint64]
	selected         *ui.Signal[any]
	focusList        *ui.Signal[bool]
	fileDragActive   *ui.Signal[bool]
	rows             map[int64]*ui.Signal[uint64]
}

type historyScope struct {
	instance string
	epoch    uint64
}

func newNativePresentation() *nativePresentation {
	return &nativePresentation{
		pendingDark: ui.NewSignal[*bool](nil),
		appearance:  ui.NewSignal(nativeWindowAppearance{}), surface: ui.NewSignal(nativeWindowSurface{}),
		pane:   ui.NewSignal(paneHistory),
		chrome: ui.NewSignal(nativeWindowChrome{}), status: ui.NewSignal(nativeWindowStatus{}),
		backgroundUpdate: ui.NewSignal(nativeBackgroundUpdate{}),
		dialogs:          ui.NewSignal(nativeWindowDialogs{}), history: ui.NewSignal(uint64(0)), historyLayout: ui.NewSignal(uint64(0)),
		selected:       ui.NewSignal[any](nil),
		focusList:      ui.NewSignal(false),
		fileDragActive: ui.NewSignal(false),
		rows:           make(map[int64]*ui.Signal[uint64]),
	}
}

func (n *nativeMain) currentPane() nativePane {
	switch {
	case n.showSettings:
		return paneSettings
	case n.showEmoji:
		return paneEmoji
	case n.tagLibrary != nil:
		return paneTags
	default:
		return paneHistory
	}
}

func (n *nativeMain) syncNativeAppearance() {
	n.presentation.appearance.Set(nativeWindowAppearance{
		base: n.windowFrame().Kind, theme: n.theme, mode: n.mode,
		font: nativeInterfaceFont(n.preferences), monospace: n.mainMonospaceFont(),
		language: n.language(), revision: n.appearanceRevision,
	})
}

func (n *nativeMain) syncNativeView() {
	p := n.presentation
	if p == nil {
		return
	}
	pane := n.currentPane()
	n.syncNativeAppearance()
	state := n.history.State()
	p.surface.Set(nativeWindowSurface{
		opacity: n.currentSurfaceOpacity(), backgroundOpacity: n.currentBackgroundOpacity(),
		bordered: n.preferences["app.show_app_border"] != "false", bitmap: n.authorizedBackground(),
		refract: n.preferences[protocol.SettingGlassRefraction] == "true",
		scope:   historyScope{state.ServiceInstanceId, state.PrivacyEpoch},
	})
	p.pane.Set(pane)
	p.historyLayout.Set(n.historyLayoutRevision)
	p.chrome.Set(nativeWindowChrome{
		pane: pane, pinned: n.preferenceController.Displayed(nil, "app.window_pinned", strconv.FormatBool(n.pinned)) == "true",
		lockPin: n.preferenceUnavailable("app.window_pinned"), lockClear: n.session == nil || n.mutating || n.history.Failed(),
		locked: n.profile.Locked(), busy: n.mutating,
		showTags: n.preferences["app.tag_manager_enabled"] != "false", showEmoji: n.preferences["app.emoji_panel_enabled"] == "true",
	})
	p.status.Set(nativeWindowStatus{
		macPasteWarning: n.macPaste.warning,
		sourcePaused:    n.sourceCapturePaused(), macSourceRules: n.macSourceRules, sourceSaving: n.preferenceBusy(sourceExclusionsSetting),
		gnome: n.gnomeSetup, notice: n.notice, failed: n.history.Failed(), private: n.private, canImport: n.clipboardImport,
		importBusy: n.clipboardImporter.Pending(), busy: n.mutating, connected: n.session != nil,
	})
	n.syncBackgroundUpdate()
	dialogs := nativeWindowDialogs{
		gnomeConfirm: n.gnomeSetup.confirming,
		clear:        n.history.ClearConfirmation(), tags: n.tags, backup: n.backup,
		editor: n.editor, qr: n.qr, privacy: n.privacyDialog,
	}
	if tags := n.tagLibrary; tags != nil {
		tags.syncView(n)
		dialogs.tagDialog, dialogs.entryDelete, dialogs.tagBatch = tags.dialog, tags.entryDelete, tags.batch.pending
	}
	if pane == paneSettings {
		dialogs.themePreview = n.themePreview
		dialogs.reset = n.preferenceController.ResetConfirmation()
		dialogs.restartExplorer = n.winV.View(n.winVScope()).Confirming
		if candidate, pending := n.updater.Confirmation(); pending && n.settingsPaneVisible("about") {
			dialogs.updateVersion = candidate.Version
		}
	} else if n.winV.View(n.winVScope()).Confirming {
		n.winV.CancelConfirmation()
	}
	// Only the transition into a keyboard dialog may acquire native focus.
	// Preference refreshes and a later blur must leave another editor alone.
	if dialogs != (nativeWindowDialogs{}) && p.dialogs.Peek() == (nativeWindowDialogs{}) {
		n.focusForInteraction()
	}
	p.dialogs.Set(dialogs)
	if index := n.history.SelectedIndex(); index >= 0 && index < n.history.Count() {
		p.selected.Set(n.history.IDAt(index))
	} else {
		p.selected.Set(nil)
	}
	p.focusList.Set(n.focusList)
	n.syncClipboardSearch()
	n.syncSettingsView()
}

func (n *nativeMain) syncHistoryView() {
	if n.presentation != nil {
		n.presentation.history.Notify()
	}
}

func (p *nativePresentation) mountHistoryRow(id int64) *ui.Signal[uint64] {
	row := ui.NewSignal(uint64(0))
	p.rows[id] = row
	ui.OnCleanup(func() {
		if p.rows[id] == row {
			delete(p.rows, id)
		}
	})
	return row
}

func (n *nativeMain) syncHistoryRow(id int64) {
	if n.presentation != nil {
		if row := n.presentation.rows[id]; row != nil {
			row.Notify()
		}
	}
}

func (n *nativeMain) historyScrollY() float32 {
	if n.historyScroll != nil {
		return n.historyScroll.Y()
	}
	return 0
}

func (n *nativeMain) viewAction(action func()) func() {
	if action == nil {
		return nil
	}
	return func() {
		action()
		n.syncNativeView()
	}
}
