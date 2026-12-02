package main

import (
	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/entryedit"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/historyhost"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/internal/desktop/native"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/internal/desktop/platform"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/uikit"
)

func (n *nativeMain) canOpenHistoryDialog() bool {
	return n.session != nil && n.history.State().ServiceInstanceId != "" && !n.mutating && !n.history.Failed() && !n.hasHistoryDialog()
}

func (n *nativeMain) closeEntryEditor() {
	if form := n.editor; form != nil {
		form.Close()
		n.editor = nil
	}
}

func (n *nativeMain) addHistoryEntry(tag string) {
	if !n.canOpenHistoryDialog() || n.showSettings || n.showEmoji {
		return
	}
	n.resetPreviewSelection()
	ports := historyhost.BindEditor(n.library.reader())
	n.editor = native.NewEntryEditor(entryedit.NewAddition(n.session, n.history.State(), tag, ports))
}

func (n *nativeMain) editHistoryEntry(row protocol.DesktopEntry, generation uint64) {
	if !n.canOpenHistoryDialog() || generation != n.history.Generation() || n.showSettings ||
		!entryedit.SupportsKind(row.ContentType) {
		return
	}
	protected := nativeConcealed(row)
	if protected && !n.canUseProtectedRow(row) {
		n.notice = n.text("privacy_reveal_first")
		return
	}
	n.resetPreviewSelection()
	session := n.session
	ports := historyhost.BindEditor(n.library.reader())
	form := native.NewEntryEditor(entryedit.NewEdit(session, n.history.State(), row, protected, ports))
	n.editor = form
	form.Controller.Load(func(apply func()) {
		n.update(session, func() {
			if n.editor != form {
				return
			}
			if !n.entryEditorAuthorized(form) {
				n.closeEntryEditor()
				return
			}
			apply()
		})
	})
}

func (n *nativeMain) entryEditorView(c *ui.Context, kit uikit.Kit, form *native.EntryEditor) {
	if !n.entryEditorAuthorized(form) || !form.View(c, kit, n.text, n.private, n.mutating, func() { n.saveHistoryEntry(form) }) {
		n.closeEntryEditor()
	}
}

func (n *nativeMain) entryEditorAuthorized(form *native.EntryEditor) bool {
	return form.Controller.BoundTo(n.history.State()) && (!form.Protected() || platform.WindowFocused(n.window))
}

func (n *nativeMain) saveHistoryEntry(form *native.EntryEditor) {
	if n.session == nil || n.editor != form || n.mutating || !n.entryEditorAuthorized(form) {
		return
	}
	session := n.session
	n.mutating = form.Controller.Save(n.private, func(apply func() bool) {
		n.update(session, func() {
			n.mutating = false
			if n.editor == form && (!n.entryEditorAuthorized(form) || apply()) {
				n.closeEntryEditor()
			}
		})
	})
}
