package main

import (
	"context"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/tagedit"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/controls"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/uikit"
)

type nativeTagEditor struct {
	form        *tagedit.EntryForm
	open, focus bool
}

func (n *nativeMain) editTags(row protocol.DesktopEntry, generation uint64) {
	if !n.canOpenHistoryDialog() || !n.history.IsCurrent(n.history.Reference(row.Id, generation)) {
		return
	}
	n.resetPreviewSelection()
	n.tags = &nativeTagEditor{
		form: tagedit.NewEntryForm(n.history.State(), row), open: true, focus: true,
	}
}

func (n *nativeMain) tagEditorView(c *ui.Context, kit uikit.Kit, editor *nativeTagEditor) {
	form := editor.form
	if !form.BoundTo(n.history.State()) {
		n.tags = nil
		return
	}
	kit.DialogView(c, &editor.open, uikit.DialogViewOptions{
		Title: n.text("native_edit_tags"), CloseLabel: n.text("common_close"), Busy: n.mutating,
	}, func() {
		if tags := form.Tags(); len(tags) > 0 {
			var removed string
			ui.Scroll(c).MaxHeight(105).Children(func() {
				ui.Column(c).Gap(4).Children(func() {
					for _, name := range tags {
						ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(6).Children(func() {
							ui.Text(c, name).Grow(1).SingleLine()
							remove := n.mainKit().Button(c, uikit.ButtonOptions{Label: n.text("native_remove"), Disabled: n.mutating})
							label := strings.ReplaceAll(n.text("native_remove_named_tag"), "{tag}", name)
							if remove.Label(label).Clicked() {
								removed = name
							}
						})
					}
				})
			})
			if removed != "" {
				form.Remove(removed)
			}
		}
		input := kit.TagNameField(c, &form.Name, n.text("tag_name"), n.mutating)
		input.OnTextKey(func(key ui.TextKey) bool {
			if key.Key != ui.KeyEnter || key.Mods != 0 || n.mutating {
				return false
			}
			form.Name = key.Text()
			form.Add()
			return true
		})
		if editor.focus {
			controls.RequestDialogFocus(c, input)
			editor.focus = false
		}
		if message := n.tagEditMessage(form.Feedback()); message != "" {
			ui.Text(c, message).TextColor(c.Theme().Danger).Wrap()
		}
		ui.Row(c).Gap(6).Justify(ui.End).Children(func() {
			if n.mainKit().Button(c, uikit.ButtonOptions{Label: n.text("native_add_tag"), Disabled: n.mutating || strings.TrimSpace(form.Name) == ""}).Clicked() {
				form.Add()
				editor.focus = true
			}
			if n.mainKit().Button(c, uikit.ButtonOptions{Label: n.text("common_save"), Disabled: n.mutating}).Clicked() {
				n.saveTags(editor)
			}
		})
	}, nil)
	if !editor.open {
		n.tags = nil
	}
}

func (n *nativeMain) saveTags(editor *nativeTagEditor) {
	if n.session == nil || n.mutating || n.tags != editor || !editor.open || n.history.Failed() {
		return
	}
	form := editor.form
	if !form.BoundTo(n.history.State()) {
		n.tags = nil
		return
	}
	change, unchanged := form.Begin(n.history.State())
	if unchanged {
		editor.open = false
	}
	if change == nil {
		return
	}
	session, library := n.session, n.library
	n.mutating = true
	go func() {
		ctx, cancel := context.WithTimeout(session, 4*time.Second)
		defer cancel()
		err := change.Apply(ctx, library.reader().Summary, library.MutateEntry)
		n.update(session, func() {
			n.mutating = false
			if n.tags == editor && editor.open && form.Finish(change, n.history.State(), err) {
				n.tags = nil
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
