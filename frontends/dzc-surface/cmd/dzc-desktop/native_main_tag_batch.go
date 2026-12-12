package main

import (
	"context"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/tagbatch"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/controls"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/patterns"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/uikit"
)

type nativeTagBatch struct {
	model   tagbatch.Controller
	notice  string
	failed  bool
	pending *nativeTagBatchConfirmation
}

type nativeTagBatchConfirmation struct {
	open         *ui.Signal[bool]
	confirmation *tagbatch.Confirmation
	message      string
}

func (n *nativeMain) tagBatchScope() tagbatch.Scope {
	filter, state := n.history.Filter(), n.history.State()
	return tagbatch.Scope{
		Tag: filter.Tag, Query: filter.Query, Instance: state.ServiceInstanceId,
		Generation: n.history.Generation(), Revision: state.HistoryRevision, Epoch: state.PrivacyEpoch,
	}
}

func (n *nativeMain) activeTagBatch() *nativeTagBatch {
	if tags := n.tagLibrary; tags != nil && tags.batch.model.Enabled() {
		return &tags.batch
	}
	return nil
}

func (n *nativeMain) tagBatchReady(batch *nativeTagBatch) bool {
	return n.session != nil && n.activeTagBatch() == batch && !n.mutating && !n.history.Failed() &&
		n.history.Filter().Tag != "" && n.history.Filter() == n.historyFilter() &&
		batch.model.Generation() == n.history.Generation()
}

func (n *nativeMain) toggleTagBatchRow(batch *nativeTagBatch, id int64, generation uint64) {
	if batch.pending != nil || !n.tagBatchReady(batch) || id <= 0 || generation != n.history.Generation() {
		return
	}
	batch.notice, batch.failed = "", false
	if !batch.model.Toggle(id) {
		batch.notice = strings.ReplaceAll(n.text("tag_selection_limit"), "{limit}", strconv.Itoa(tagbatch.MaxSelectionIDs))
		batch.failed = true
	}
	n.tagLibrary.publish()
}

func (n *nativeMain) selectTagBatchMatches(batch *nativeTagBatch) {
	if !n.tagBatchReady(batch) || n.history.Reading() || n.history.Total() == 0 {
		return
	}
	batch.model.ToggleAll()
	batch.notice, batch.failed = "", false
	n.tagLibrary.publish()
}

func (n *nativeMain) navigateTagBatchRow(index int, key ui.Key) {
	n.history.SelectIndex(index)
	n.keyboard = true
	delta := 0
	switch key {
	case ui.KeyUp:
		delta = -1
	case ui.KeyDown:
		delta = 1
	case ui.KeyHome:
		delta = -index
	case ui.KeyEnd:
		delta = n.history.Count() - 1 - index
	}
	n.navigateHistory(delta)
	n.focusList = true
	n.syncNativeView()
}

func (n *nativeMain) tagBatchKey(batch *nativeTagBatch, event ui.KeyEvent) bool {
	if n.hasHistoryDialog() {
		return false
	}
	if event.Mods == ui.Ctrl && event.Key == ui.KeyA {
		n.selectTagBatchMatches(batch)
		return true
	}
	if event.Mods == 0 && event.Key == ui.KeyDelete {
		n.confirmTagBatch(batch)
		return true
	}
	return false
}

func (n *nativeMain) tagBatchToolbar(c *ui.Context, toolbar *patterns.Toolbar, tags *nativeTagLibrary) {
	batch := &tags.batch
	read := func() {
		tags.watch()
		if n.presentation != nil {
			n.presentation.history.Get()
		}
	}
	enabled := func() bool { read(); return batch.model.Enabled() }
	count := func() uint64 { read(); return batch.model.Count(n.history.Total()) }
	ready := func() bool { read(); return !n.tagActionBusy() && n.tagBatchReady(batch) && !n.history.Reading() }
	label := func() string {
		read()
		if batch.model.AllSelected() {
			return n.text("tag_clear_selection")
		}
		if n.history.Filter().Query != "" {
			return n.text("tag_select_all_matches")
		}
		return n.text("tag_select_all")
	}
	ui.Show(enabled, func() {
		ui.DynamicOn(label, func(selectLabel string) {
			toolbar.SelectionToolbar(c, controls.BatchToolbarOptions{
				SelectLabel: selectLabel, CountLabel: func() string {
					return strings.ReplaceAll(n.text("tag_selected_count"), "{count}", strconv.FormatUint(count(), 10))
				},
				ActionLabel: n.text("common_delete"), AllSelected: func() bool { read(); return batch.model.AllSelected() },
				SelectDisabled: func() bool { return !ready() || n.history.Total() == 0 },
				ActionDisabled: func() bool { return !ready() || count() == 0 },
				OnSelect:       func() { n.selectTagBatchMatches(batch) }, OnAction: func() { n.confirmTagBatch(batch) },
			})
		})
	})
	notice := func() string { read(); return batch.notice }
	ui.Text(notice).Style(style.Padding(0, 7, 6, 3), style.Wrap(true), style.TextColor(func() style.Color {
		read()
		if batch.failed {
			return c.Theme().Danger
		}
		return c.Theme().TextMuted
	})).Hidden(func() bool { return notice() == "" })
}

func (n *nativeMain) confirmTagBatch(batch *nativeTagBatch) {
	if !n.tagBatchReady(batch) || n.history.Reading() || n.hasHistoryDialog() {
		return
	}
	confirmation := batch.model.Prepare(n.tagBatchScope(), n.history.Total())
	if confirmation == nil {
		return
	}
	message := n.text("tag_batch_delete_confirm")
	if confirmation.All() {
		message = n.text("tag_batch_delete_all_confirm")
	}
	message = strings.NewReplacer("{count}", strconv.FormatUint(confirmation.Count(), 10), "{tag}", confirmation.Tag()).Replace(message)
	n.resetPreviewSelection()
	batch.pending = &nativeTagBatchConfirmation{open: ui.NewSignal(true), confirmation: confirmation, message: message}
	n.syncNativeView()
}

func (n *nativeMain) tagBatchDialog(c *ui.Context, kit uikit.Kit, tags *nativeTagLibrary) {
	batch := &tags.batch
	dialog := batch.pending
	ui.Watch(dialog.open.Get, func(open, _ bool) {
		if !open && n.tagLibrary == tags && batch.pending == dialog {
			batch.model.Cancel(dialog.confirmation)
			batch.pending = nil
			tags.publish()
			n.syncNativeView()
		}
	})
	n.nativeConfirmation(c, kit, dialog.open, uikit.EditorDialog, controls.ConfirmationOptions{
		DialogOptions: controls.DialogOptions{Title: n.text("tag_batch_delete_title"), Busy: n.tagActionBusy},
		CloseLabel:    n.text("common_close"), Message: dialog.message,
		CancelLabel: n.text("common_cancel"), ConfirmLabel: n.text("common_delete"),
		OnConfirm: func() { n.deleteTagBatch(tags, dialog) },
	})
}

func (n *nativeMain) deleteTagBatch(tags *nativeTagLibrary, dialog *nativeTagBatchConfirmation) {
	batch := &tags.batch
	if n.tagLibrary != tags || batch.pending != dialog || !dialog.open.Peek() || n.mutating {
		return
	}
	if !n.tagBatchReady(batch) {
		n.rejectTagBatch(batch, dialog)
		return
	}
	params, ok := batch.model.Dispatch(dialog.confirmation, n.tagBatchScope())
	if !ok {
		n.rejectTagBatch(batch, dialog)
		return
	}
	n.mutating = true
	n.syncNativeView()
	session, library := n.session, n.library
	go func() {
		ctx, cancel := context.WithTimeout(session, 10*time.Second)
		defer cancel()
		deleted, err := library.DeleteTagEntries(ctx, params)
		n.update(session, func() {
			n.mutating = false
			if n.tagLibrary != tags || batch.pending != dialog || !batch.model.Complete(dialog.confirmation) {
				return
			}
			batch.pending = nil
			dialog.open.Set(false)
			batch.failed = err != nil
			if err != nil {
				batch.notice = n.text("tag_action_failed")
			} else {
				batch.notice = strings.ReplaceAll(n.text("tag_batch_deleted"), "{count}", strconv.FormatUint(deleted, 10))
			}
			n.history.Reset(n.history.State(), n.history.Filter())
			n.list.Reset()
			tags.publish()
			n.syncHistoryView()
			n.loadPage()
			n.tagCatalog.Invalidate()
			n.loadTagCatalog()
		})
	}()
}

func (n *nativeMain) rejectTagBatch(batch *nativeTagBatch, dialog *nativeTagBatchConfirmation) {
	batch.pending = nil
	dialog.open.Set(false)
	batch.model.Cancel(dialog.confirmation)
	batch.model.Clear(n.history.Generation())
	batch.notice, batch.failed = n.text("tag_selection_changed"), false
	n.tagLibrary.publish()
	n.syncNativeView()
	n.syncHistoryView()
}
