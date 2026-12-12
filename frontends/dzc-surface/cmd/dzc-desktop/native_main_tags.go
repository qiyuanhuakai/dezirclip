package main

import (
	"context"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/tagedit"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/controls"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/patterns"
)

type nativeTagEditor struct {
	form    *tagedit.EntryForm
	open    *ui.Signal[bool]
	name    *ui.Signal[string]
	changed *ui.Signal[uint64]
}

func newNativeTagEditor(form *tagedit.EntryForm) *nativeTagEditor {
	return &nativeTagEditor{
		form: form, open: ui.NewSignal(true), name: ui.NewSignal(form.Name), changed: ui.NewSignal(uint64(0)),
	}
}

func (editor *nativeTagEditor) publish() {
	editor.name.Set(editor.form.Name)
	editor.changed.Notify()
}

func (n *nativeMain) editTags(row protocol.DesktopEntry, generation uint64) {
	if !n.canOpenHistoryDialog() || !n.history.IsCurrent(n.history.Reference(row.Id, generation)) {
		return
	}
	n.focusForInteraction()
	n.resetPreviewSelection()
	n.tags = newNativeTagEditor(tagedit.NewEntryForm(n.history.State(), row))
	n.syncNativeView()
}

func (n *nativeMain) closeTagEditor(editor *nativeTagEditor) {
	if n.tags == editor {
		n.tags = nil
		editor.open.Set(false)
		n.syncNativeView()
	}
}

func (n *nativeMain) tagEditorView(c *ui.Context, kit *patterns.Dialogs, editor *nativeTagEditor) {
	form := editor.form
	if !form.BoundTo(n.history.State()) {
		n.closeTagEditor(editor)
		return
	}
	busy := func() bool {
		if n.presentation != nil {
			return n.presentation.chrome.Get().busy
		}
		return n.mutating
	}
	ui.Watch(editor.open.Get, func(open, _ bool) {
		if !open {
			n.closeTagEditor(editor)
		}
	})
	kit.DialogView(c, editor.open, patterns.DialogViewOptions{
		Title: n.text("native_edit_tags"), CloseLabel: n.text("common_close"), Busy: busy,
	}, func() {
		tags := ui.NewMemoFunc(func() []string {
			editor.changed.Get()
			return form.Tags()
		}, nil)
		shelf := ui.ScrollView().Style(style.Width(style.Fill), style.MaxHeight(105)).
			Hidden(func() bool { return len(tags.Get()) == 0 })
		shelf.Children(func() {
			ui.Column().Style(style.Gap(4)).Children(func() {
				ui.Dynamic(func() {
					for _, name := range tags.Get() {
						ui.Row().Key(name).Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(6)).Children(func() {
							ui.Text(name).Style(style.Grow(1), style.Wrap(false))
							label := strings.ReplaceAll(n.text("native_remove_named_tag"), "{tag}", name)
							kit.Button(c, controls.CommandOptions{Label: n.text("native_remove")}).Label(label).Disabled(busy).OnClick(func() {
								if n.tags != editor || n.mutating || !form.BoundTo(n.history.State()) {
									return
								}
								form.Remove(name)
								editor.changed.Notify()
							})
						})
					}
				})
			})
		})
		input := kit.NameField(c, editor.name, n.text("tag_name"), busy)
		add := func(name string) {
			if n.tags != editor || n.mutating || !editor.open.Peek() || !form.BoundTo(n.history.State()) {
				return
			}
			form.Name = name
			form.Add()
			editor.publish()
		}
		input.OnTextKey(func(key ui.TextKey) bool {
			if key.Key != ui.KeyEnter || key.Mods != 0 || n.mutating {
				return false
			}
			add(key.Text())
			return true
		})
		controls.RequestDialogFocus(input.Element)
		message := func() string {
			editor.changed.Get()
			return n.tagEditMessage(form.Feedback())
		}
		ui.Text(message).Style(style.TextColor(c.Theme().Danger), style.Wrap(true)).
			Hidden(func() bool { return message() == "" })
		ui.Row().Style(style.Gap(6), style.Justify(style.End)).Children(func() {
			disabled := func() bool { return busy() || strings.TrimSpace(editor.name.Get()) == "" }
			kit.Button(c, controls.CommandOptions{Label: n.text("native_add_tag")}).Disabled(disabled).OnClick(func() {
				add(editor.name.Peek())
				input.Focus()
			})
			kit.Button(c, controls.CommandOptions{Label: n.text("common_save")}).Disabled(busy).
				OnClick(func() { n.saveTags(editor) })
		})
	}, nil)
}

func (n *nativeMain) saveTags(editor *nativeTagEditor) {
	if n.session == nil || n.mutating || n.tags != editor || !editor.open.Peek() || n.history.Failed() {
		return
	}
	form := editor.form
	if !form.BoundTo(n.history.State()) {
		n.closeTagEditor(editor)
		return
	}
	form.Name = editor.name.Peek()
	change, unchanged := form.Begin(n.history.State())
	if unchanged {
		n.closeTagEditor(editor)
		return
	}
	if change == nil {
		return
	}
	editor.publish()
	session, library := n.session, n.library
	n.mutating = true
	n.syncNativeView()
	go func() {
		ctx, cancel := context.WithTimeout(session, 4*time.Second)
		defer cancel()
		err := change.Apply(ctx, library.reader().Summary, library.MutateEntry)
		n.update(session, func() {
			n.mutating = false
			if n.tags != editor || !editor.open.Peek() {
				return
			}
			if form.Finish(change, n.history.State(), err) {
				n.closeTagEditor(editor)
			} else {
				editor.publish()
			}
		})
	}()
}

func (n *nativeMain) tagEditMessage(feedback tagedit.Feedback) string {
	switch feedback {
	case tagedit.NameTooLong:
		return n.text("native_tag_length")
	case tagedit.ReservedTag:
		return n.text("tag_protected", "Choose a name outside the reserved sensitive tags.")
	case tagedit.EntryChanged:
		return n.text("tag_selection_changed", "Tags changed. Close and reopen this editor to load the latest tags.")
	case tagedit.WriteFailed:
		return n.text("tag_action_failed", "Could not save tags.")
	}
	return ""
}
