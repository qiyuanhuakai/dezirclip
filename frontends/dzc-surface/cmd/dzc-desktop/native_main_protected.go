package main

import (
	"context"
	"runtime"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/disclosure"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/internal/desktop/platform"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/controls"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/patterns"
)

type nativeProtectedBody struct {
	summary     string
	image       ui.ImageSource
	attachments []patterns.PreviewAttachment
	rich        *patterns.ItemCardRichText
	ocrStatus   string
}

func protectedRowKey(row protocol.DesktopEntry) disclosure.Key {
	return disclosure.Key{ID: row.Id, Timestamp: row.Timestamp}
}

func (n *nativeMain) protectionScope(generation uint64) disclosure.Scope {
	state := n.history.State()
	return disclosure.Scope{Host: state.ServiceInstanceId, Epoch: state.PrivacyEpoch, Generation: generation}
}

func (n *nativeMain) protectedBody(row protocol.DesktopEntry) *nativeProtectedBody {
	body, _, _ := n.disclosure.Lookup(protectedRowKey(row), n.protectionScope(n.history.Generation()))
	return body
}

func (n *nativeMain) protectedContext(row protocol.DesktopEntry) context.Context {
	_, lifetime, _ := n.disclosure.Lookup(protectedRowKey(row), n.protectionScope(n.history.Generation()))
	return lifetime
}

func (n *nativeMain) canUseProtectedRow(row protocol.DesktopEntry) bool {
	return n.protectedContext(row) != nil && n.disclosureFocused()
}

func (n *nativeMain) closeProtectedMedia(key disclosure.Key) {
	if source, open := n.ocr.PreviewSource(); open && source.Protected && source.ID == key.ID && source.Timestamp == key.Timestamp {
		n.ocr.ClosePreview()
	}
	if n.preview != nil && n.preview.flyout.EntryID() == key.ID {
		n.closePreview()
	}
}

func (n *nativeMain) clearProtectedRows() bool {
	n.pendingDisclosure = nil
	bulk := n.disclosure.HasBatch()
	retired := n.disclosure.Clear()
	for _, key := range retired {
		n.closeProtectedMedia(key)
		n.syncHistoryRow(key.ID)
	}
	if tags := n.tagLibrary; bulk && tags != nil && tags.view != nil {
		actions := tags.view.actions.Peek()
		actions.revealing = false
		tags.view.actions.Set(actions)
	}
	return bulk || len(retired) != 0
}

func (n *nativeMain) pruneProtectedRows(first, last int) {
	if !n.disclosure.HasRows() {
		return
	}
	first, last = max(0, first), min(last, n.history.Count()-1)
	visible := make(map[disclosure.Key]struct{}, max(0, last-first+1))
	for index := first; index <= last; index++ {
		if n.historyRowVisible(index) {
			visible[protectedRowKey(n.history.Row(index))] = struct{}{}
		}
	}
	for _, key := range n.disclosure.Prune(visible) {
		n.closeProtectedMedia(key)
	}
}

func (n *nativeMain) protectedRowAction(row protocol.DesktopEntry, generation uint64) patterns.ToolbarAction {
	icon, label := controls.Glyph("Eye"), n.text("native_reveal_sensitive")
	revealed := n.disclosure.Active(protectedRowKey(row), n.protectionScope(generation))
	if revealed {
		icon, label = controls.Glyph("EyeOff"), n.text("native_hide_sensitive")
	}
	return patterns.ToolbarAction{
		Icon: icon, Label: label, Active: revealed, Disabled: n.mutating || n.history.Failed(),
		Run: func() { n.revealRow(row, generation, true) },
	}
}

type disclosureFocus struct {
	session context.Context
	scope   disclosure.Scope
	expires time.Time
	show    func()
}

func (n *nativeMain) disclosureFocused() bool {
	return n.window != nil && platform.WindowFocused(n.window) &&
		(runtime.GOOS != "darwin" || mygo.App.IsActive())
}

// AppKit may deliver key-window and application activation in either order,
// after the click handler has returned. Only an explicit disclosure may wait
// for them. Neither scrolling nor a later focus event can start a new read.
func (n *nativeMain) withDisclosureFocus(scope disclosure.Scope, show func()) {
	if runtime.GOOS != "darwin" || n.window == nil {
		n.focusForInteraction()
		if n.protectionScope(n.history.Generation()) == scope {
			show()
		}
		return
	}
	if !n.window.IsVisible() {
		return
	}
	const timeout = 1500 * time.Millisecond
	request := &disclosureFocus{n.session, scope, time.Now().Add(timeout), show}
	n.pendingDisclosure = request
	if !mygo.App.IsActive() {
		n.capturePassiveTarget()
		mygo.App.Focus()
	}
	n.focusForInteraction()
	n.finishDisclosureFocus()
	if n.pendingDisclosure == request {
		time.AfterFunc(timeout, func() {
			n.updateIfChanged(request.session, func() bool {
				if n.pendingDisclosure != request {
					return false
				}
				n.pendingDisclosure = nil
				n.notice = n.text("privacy_action_failed")
				return true
			})
		})
	}
}

func (n *nativeMain) finishDisclosureFocus() {
	request := n.pendingDisclosure
	if request == nil || !n.disclosureFocused() {
		return
	}
	n.pendingDisclosure = nil
	if n.session != request.session || request.session.Err() != nil || !n.window.IsVisible() || n.mutating ||
		n.history.Failed() || request.scope != n.protectionScope(n.history.Generation()) || time.Now().After(request.expires) {
		return
	}
	request.show()
	n.syncNativeView()
}

func (n *nativeMain) setTagDisclosure(tags *nativeTagLibrary, reveal bool) {
	if tags == nil || n.tagLibrary != tags {
		return
	}
	n.clearProtectedRows()
	if !reveal {
		n.syncHistoryView()
		return
	}
	session, selected := n.session, tags.Selected
	scope := n.protectionScope(n.history.Generation())
	if session == nil || session.Err() != nil || selected == "" || n.history.Reading() || n.history.Failed() || n.history.Count() == 0 || n.mutating {
		return
	}
	n.withDisclosureFocus(scope, func() {
		if n.session == session && session.Err() == nil && n.tagLibrary == tags && selected == tags.Selected {
			n.disclosure.StartBatch(scope)
			n.syncHistoryView()
		}
	})
}

func (n *nativeMain) revealTaggedRow(row protocol.DesktopEntry, generation uint64) {
	if n.tagLibrary != nil && n.disclosure.HasBatch() {
		n.revealRow(row, generation, false)
	}
}

func (n *nativeMain) revealRow(row protocol.DesktopEntry, generation uint64, manual bool) {
	if n.session == nil || generation != n.history.Generation() || n.history.Failed() || n.mutating || !nativeConcealed(row) {
		return
	}
	if manual && !n.disclosure.Active(protectedRowKey(row), n.protectionScope(generation)) {
		n.withDisclosureFocus(n.protectionScope(generation), func() { n.readProtectedRow(row, generation, true) })
		return
	}
	n.readProtectedRow(row, generation, manual)
}

func (n *nativeMain) readProtectedRow(row protocol.DesktopEntry, generation uint64, manual bool) {
	key := protectedRowKey(row)
	focused := n.disclosureFocused()
	request, outcome := n.disclosure.Begin(n.session, key, n.protectionScope(generation), focused, manual)
	if outcome == disclosure.Concealed {
		n.closeProtectedMedia(key)
		n.syncHistoryRow(row.Id)
	}
	if request == nil {
		return
	}
	session, language := n.session, n.language()
	thumbnailSize := n.cardKey(row).dimension
	n.notice = ""
	go func() {
		ctx, cancel := request.ReadContext()
		defer cancel()
		params := request.Parameters()
		if row.ContentType == "image" {
			size := thumbnailSize
			omitText := true
			params.ThumbnailDimension = &size
			params.OmitOcrText = &omitText
		}
		if row.ContentType == "rich_text" {
			size := uint32(historyRichImageDimension)
			params.ThumbnailDimension = &size
		}
		result, state, err := n.library.reader().Entry(ctx, params)
		var body *nativeProtectedBody
		if err == nil && ctx.Err() == nil && request.Matches(result, state) {
			body = newProtectedBody(result, language)
		}
		n.update(session, func() {
			focused := n.disclosureFocused()
			switch n.disclosure.Complete(request, n.protectionScope(n.history.Generation()), focused, body, body != nil) {
			case disclosure.Failed:
				n.closeProtectedMedia(key)
				n.notice = n.text("privacy_action_failed", "Could not reveal the sensitive entry")
			case disclosure.Concealed:
				n.closeProtectedMedia(key)
			}
			n.syncHistoryRow(row.Id)
		})
	}()
}

func newProtectedBody(row protocol.DesktopEntry, language nativeLanguage) *nativeProtectedBody {
	summary := visibleCardSummary(row, language)
	for index := range summary {
		if index >= 4096 {
			summary = strings.Clone(summary[:index]) + "…"
			break
		}
	}
	body := &nativeProtectedBody{summary: strings.Clone(summary)}
	switch row.ContentType {
	case "image":
		body.image = decodePreviewSource(row.Content, historyImageEncodedLimit)
		if row.OcrStatus != nil {
			body.ocrStatus = *row.OcrStatus
		}
	case "file", "files", "video":
		markup := ""
		if row.HtmlContent != nil {
			markup = *row.HtmlContent
		}
		body.attachments = parsePreviewAttachments(markup, row.Preview)
	case "rich_text":
		if row.HtmlContent != nil {
			body.rich = patterns.ParseItemCardRichText(*row.HtmlContent)
		}
	}
	return body
}
