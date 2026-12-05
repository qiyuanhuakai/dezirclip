package native

import (
	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/entryedit"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/controls"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/uikit"
)

// EntryEditor adapts the controller snapshot to MyGo's bound input fields.
type EntryEditor struct {
	Controller *entryedit.Controller
	open       bool
	draftReady bool
	draft      entryedit.Draft
}

func NewEntryEditor(controller *entryedit.Controller) *EntryEditor {
	return &EntryEditor{Controller: controller, open: true}
}

func (e *EntryEditor) Protected() bool { return e.Controller.Protected() }

func (e *EntryEditor) View(c *ui.Context, kit uikit.Kit, text func(string, ...string) string, private, busy bool, save func()) bool {
	model := e.Controller
	if e.draftReady {
		model.SetDraft(e.draft)
	}
	state := model.State()
	busy = busy || state.Saving
	if state.Phase == entryedit.Closed {
		return false
	}
	title := text("add_item")
	if model.Editing() {
		title = text("edit_item")
	} else if model.Tagged() {
		title = text("add_item", "Add tagged entry")
	}
	kit.DialogView(c, &e.open, uikit.DialogViewOptions{Title: title, CloseLabel: text("common_close"), Busy: busy}, func() {
		_, height := c.Size()
		ui.Scroll(c).FillWidth().MaxHeight(max(72, height-130)).Children(func() {
			ui.Column(c).FillWidth().Gap(7).Children(func() {
				switch state.Phase {
				case entryedit.Loading:
					ui.Text(c, text("common_loading"))
				case entryedit.Ready:
					e.fields(c, kit, text, state.Draft, private, busy)
				}
				if feedback := editorFeedbackMessage(state.Feedback, text); feedback != "" {
					ui.Text(c, feedback).TextColor(c.Theme().Danger).Wrap()
				}
			})
		})
	}, func() {
		kit.DialogActions(c, uikit.EditorDialog, controls.DialogActionsOptions{
			CancelLabel: text("common_cancel"), ConfirmLabel: text("common_save"), Busy: busy, ConfirmDisabled: !model.CanSave(private),
			OnCancel: func() { e.open = false },
			OnConfirm: func() {
				model.SetDraft(e.draft)
				save()
			},
		})
	})
	return e.open
}

func editorFeedbackMessage(feedback entryedit.Feedback, text func(string, ...string) string) string {
	switch feedback {
	case entryedit.ReadFailed:
		return text("native_editor_load_failed")
	case entryedit.TooLarge:
		return text("native_editor_too_large")
	case entryedit.Conflict:
		return text("native_editor_conflict")
	case entryedit.SaveFailed:
		return text("native_editor_save_failed")
	default:
		return ""
	}
}

func (e *EntryEditor) fields(c *ui.Context, kit uikit.Kit, text func(string, ...string) string, initial entryedit.Draft, private, busy bool) {
	first := !e.draftReady
	if first {
		e.draft, e.draftReady = initial, true
	}
	update := func() { e.Controller.SetDraft(e.draft) }
	if !e.Controller.Editing() {
		kit.Select(c, &e.draft.Kind, text("native_entry_type"), []uikit.SelectOption{
			{Value: "text", Label: text("type_text")},
			{Value: "code", Label: text("type_code")},
		}, busy).OnChange(update)
	}
	field := kit.TextArea(c, &e.draft.Text, "").FillWidth().Height(126).
		Label(text("native_entry_text")).Placeholder(text("input_content_placeholder")).ReadOnly(busy).OnChange(update)
	if first {
		controls.RequestDialogFocus(c, field)
	}
	if private {
		label, hint := text("privacy_manual_confirm"), text("privacy_manual_hint")
		if e.Controller.Editing() {
			label, hint = text("privacy_manual_edit_confirm"), text("privacy_manual_edit_hint")
		}
		kit.Checkbox(c, &e.draft.Confirmed, label).Disabled(busy).OnChange(update)
		ui.Text(c, hint).TextColor(c.Theme().TextMuted).Wrap()
	}
}

func (e *EntryEditor) Close() {
	e.Controller.Close()
	e.open, e.draftReady, e.draft = false, false, entryedit.Draft{}
}
