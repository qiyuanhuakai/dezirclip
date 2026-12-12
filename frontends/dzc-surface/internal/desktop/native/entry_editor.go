package native

import (
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/entryedit"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/controls"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/patterns"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/uikit"
)

// EntryEditor adapts the controller snapshot to MyGo's retained input fields.
type EntryEditor struct {
	Controller   *entryedit.Controller
	open         *ui.Signal[bool]
	canSave      *ui.Signal[bool]
	kind         *ui.Signal[string]
	content      *ui.Signal[string]
	confirmed    *ui.Signal[bool]
	presentation *ui.Signal[editorPresentation]
}

type editorPresentation struct {
	phase    entryedit.Phase
	feedback entryedit.Feedback
	saving   bool
}

func NewEntryEditor(controller *entryedit.Controller) *EntryEditor {
	editor := &EntryEditor{Controller: controller, open: ui.NewSignal(true), canSave: ui.NewSignal(false),
		presentation: ui.NewSignal(editorPresentation{})}
	editor.Publish()
	return editor
}

func (e *EntryEditor) Protected() bool { return e.Controller.Protected() }
func (e *EntryEditor) Open() bool      { return e.open.Get() }

func (e *EntryEditor) Publish() {
	state := e.Controller.State()
	e.presentation.Set(editorPresentation{phase: state.Phase, feedback: state.Feedback, saving: state.Saving})
}

func (e *EntryEditor) View(c *ui.Context, dialogs *patterns.Dialogs, kit uikit.Kit, recipe *controls.Kit, text func(string, ...string) string, private, busy bool, save func()) bool {
	model := e.Controller
	isBusy := func() bool { return busy || e.presentation.Get().saving }
	if model.State().Phase == entryedit.Closed {
		return false
	}
	title := text("add_item")
	if model.Editing() {
		title = text("edit_item")
	} else if model.Tagged() {
		title = text("add_item", "Add tagged entry")
	}

	body := func() {
		ui.Column().Style(style.Width(style.Fill), style.Gap(7)).Children(func() {
			ui.DynamicOn(func() entryedit.Phase { return e.presentation.Get().phase }, func(phase entryedit.Phase) {
				switch phase {
				case entryedit.Loading:
					ui.Text(text("common_loading"))
				case entryedit.Ready:
					e.fields(c, kit, recipe, text, model.State().Draft, private, isBusy)
				}
			})
			ui.DynamicOn(func() entryedit.Feedback { return e.presentation.Get().feedback }, func(state entryedit.Feedback) {
				if feedback := editorFeedbackMessage(state, text); feedback != "" {
					ui.Text(feedback).Style(style.TextColor(c.Theme().Danger))
				}
			})
		})
	}
	actions := controls.DialogActionsOptions{
		CancelLabel: text("common_cancel"), ConfirmLabel: text("common_save"), Busy: isBusy,
		ConfirmDisabled: func() bool { return !e.canSave.Get() || !model.CanSave(private) },
		OnCancel: func() {
			if !isBusy() {
				e.open.Set(false)
			}
		},
		OnConfirm: func() {
			e.updateDraft(private)
			if !isBusy() && model.CanSave(private) {
				save()
			}
		},
	}
	closeLabel := text("common_close")
	if recipe == nil {
		dialogs.DialogView(c, e.open, patterns.DialogViewOptions{Title: title, CloseLabel: closeLabel, Busy: isBusy}, func() {
			ui.ScrollView().Style(style.Width(style.Fill), style.MaxHeight(func() float32 {
				return max(72, c.Size().Get().Height-130)
			})).Children(body)
		}, func() {
			dialogs.DialogActions(c, patterns.EditorDialog, actions)
		})
	} else {
		recipeScrollableDialog(c, *recipe, e.open, controls.DialogOptions{
			Title: title, Busy: isBusy,
		}, closeLabel, body, func() {
			recipeDialogActions(c, *recipe, actions)
		})
	}
	return e.open.Get()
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

func (e *EntryEditor) fields(c *ui.Context, kit uikit.Kit, recipe *controls.Kit, text func(string, ...string) string, initial entryedit.Draft, private bool, busy func() bool) {
	first := e.content == nil
	if first {
		e.kind = ui.NewSignal(initial.Kind)
		e.content = ui.NewSignal(initial.Text)
		e.confirmed = ui.NewSignal(initial.Confirmed)
		e.canSave.Set(e.Controller.CanSave(private))
	}
	changed := func() { e.updateDraft(private) }
	if !e.Controller.Editing() {

		if recipe == nil {
			kit.Select(c, e.kind, text("native_entry_type"), []uikit.SelectOption{
				{Value: "text", Label: text("type_text")},
				{Value: "code", Label: text("type_code")},
			}, false).Disabled(busy).OnChange(changed)
		} else {
			ui.DynamicOn(busy, func(disabled bool) {
				recipe.RadioGroup(c, e.kind, controls.RadioGroupOptions{
					Label: text("native_entry_type"), Disabled: disabled, OnChange: changed,
					Options: []controls.RadioOption{
						{Value: "text", Label: text("type_text")},
						{Value: "code", Label: text("type_code")},
					},
				})
			})
		}
	}
	label, placeholder := text("native_entry_text"), text("input_content_placeholder")
	var field *ui.TextAreaElement
	if recipe == nil {
		field = kit.TextArea(c, e.content, label)
		field.Placeholder(placeholder)
		field.Element.ReadOnly(busy)
	} else {
		field = recipe.TextArea(c, e.content, controls.FieldOptions{Label: label, Placeholder: placeholder}).ReadOnly(busy)
	}
	control := field.Element.Style(style.Width(style.Fill), style.Height(126)).OnChange(changed)
	if first {
		controls.RequestDialogFocus(control)
	}
	if private {
		label, hint := text("privacy_manual_confirm"), text("privacy_manual_hint")
		if e.Controller.Editing() {
			label, hint = text("privacy_manual_edit_confirm"), text("privacy_manual_edit_hint")
		}
		if recipe == nil {
			kit.Checkbox(c, e.confirmed, label).Disabled(busy).OnChange(changed)
		} else {
			recipe.Checkbox(c, e.confirmed, controls.CheckboxOptions{Label: label, Disabled: busy, OnChange: changed})
		}
		ui.Text(hint).Style(style.TextColor(c.Theme().TextMuted))
	}
}

func (e *EntryEditor) updateDraft(private bool) {
	if e.content != nil {
		e.Controller.SetDraft(entryedit.Draft{Kind: e.kind.Get(), Text: e.content.Get(), Confirmed: e.confirmed.Get()})
		e.canSave.Set(e.Controller.CanSave(private))
	}
}

func (e *EntryEditor) Close() {
	e.Controller.Close()
	e.open.Set(false)
	if e.content != nil {
		e.content.Set("")
		e.kind, e.content, e.confirmed = nil, nil, nil
	}
	e.canSave.Set(false)
}
