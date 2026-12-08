package native

import (
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/controls"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/uikit"
)

// backupView keeps a single product form for the reviewed recipe and CSS catalogs.
type backupView struct {
	context *ui.Context
	legacy  uikit.Kit
	recipe  *controls.Kit
}

func (v backupView) dialog(open *ui.Signal[bool], title string, busy func() bool, body, footer func()) {
	if v.recipe == nil {
		v.legacy.DialogView(v.context, open, uikit.DialogViewOptions{Title: title, Busy: busy, Layout: uikit.ScrollableDialog}, body, footer)
		return
	}
	c := v.context
	v.recipe.Scope(c).Children(func() {
		v.recipe.DialogWithOptions(c, open, controls.DialogOptions{Title: title, Busy: busy}, func() {
			ui.ScrollView().Style(style.Width(style.Fill), style.MinHeight(0), style.Shrink(1),
				style.MaxHeight(func() float32 { return max(40, c.Size().Get().Height-128) })).Children(func() {
				ui.Column().Style(style.Width(style.Fill), style.Gap(10)).Children(body)
			})
			footer()
		})
	})
}

func (v backupView) field(options uikit.BackupFieldOptions) {
	if v.recipe == nil {
		v.legacy.BackupField(v.context, options)
		return
	}
	ui.Column().Style(style.Width(style.Fill), style.Gap(6)).Children(func() {
		label := ui.Text(options.Label).Style(style.Wrap(true))
		ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(6)).Children(func() {
			v.recipe.Field(v.context, options.Value, controls.FieldOptions{
				Label: options.Label, ReadOnly: true, Disabled: options.Disabled, Monospace: true,
			}).Style(style.Grow(1), style.MinWidth(0)).LabelledBy(label).Tooltip(options.Value)
			v.recipe.Button(v.context, controls.ButtonOptions{Label: options.BrowseLabel, Disabled: options.Disabled}).
				Style(style.Shrink(0)).OnClick(options.OnBrowse)
		})
	})
}

func (v backupView) password(value *ui.Signal[string], label, message string, disabled bool, onChange func()) {
	const placeholder = "••••••••••••"
	if v.recipe == nil {
		v.legacy.BackupField(v.context, uikit.BackupFieldOptions{Label: label, Value: value, Placeholder: placeholder,
			Error: message, Password: true, Disabled: disabled, OnChange: onChange})
		return
	}
	ui.Column().Style(style.Width(style.Fill), style.Gap(6)).Children(func() {
		caption := ui.Text(label).Style(style.Wrap(true))
		field := v.recipe.PasswordField(v.context, value, controls.FieldOptions{
			Label: label, Placeholder: placeholder, Error: message,
			ReadOnly: disabled, Disabled: disabled, Monospace: true,
		}).LabelledBy(caption).OnChange(onChange).Style(style.Width(style.Fill))
		if message != "" {
			field.ErrorMessage(v.error(message))
		}
	})
}

func (v backupView) choices(label string, value *ui.Signal[string], choices []uikit.SelectOption, disabled bool, onChange func()) {
	if v.recipe == nil {
		v.legacy.BackupChoices(v.context, label, value, choices, disabled, onChange)
		return
	}
	options := make([]controls.RadioOption, len(choices))
	for i, choice := range choices {
		options[i] = controls.RadioOption{Value: choice.Value, Label: choice.Label, Disabled: choice.Disabled}
	}
	ui.Column().Style(style.Width(style.Fill), style.Gap(6)).Children(func() {
		ui.Text(label).Style(style.Wrap(true))
		v.recipe.RadioGroup(v.context, value, controls.RadioGroupOptions{
			Label: label, Options: options, Disabled: disabled, OnChange: onChange,
		})
	})
}

func (v backupView) confirmation(checked *ui.Signal[bool], label string, disabled bool) ui.Element {
	if v.recipe == nil {
		return v.legacy.BackupReplaceConfirmation(v.context, checked, label, disabled)
	}
	return v.recipe.Checkbox(v.context, checked, controls.CheckboxOptions{Label: label, Disabled: func() bool { return disabled }})
}

func (v backupView) preview(label string, entries []string) {
	if v.recipe == nil {
		v.legacy.BackupPreview(v.context, label, entries)
		return
	}
	if len(entries) == 0 {
		return
	}
	v.recipe.Card(v.context).Style(style.Width(style.Fill)).Children(func() {
		ui.Text(label).Style(style.Wrap(true), style.FontWeight(style.Semibold))
		ui.ScrollView().Style(style.Width(style.Fill), style.MaxHeight(110)).Children(func() {
			ui.Column().Style(style.Width(style.Fill), style.Gap(6)).Children(func() {
				for _, entry := range entries {
					ui.Text(entry).Style(style.Width(style.Fill), style.SingleLine(true)).Tooltip(entry)
				}
			})
		})
	})
}

func (v backupView) error(message string) ui.Element {
	if v.recipe == nil {
		v.legacy.BackupError(v.context, message)
		return ui.Element{}
	}
	return ui.Text(message).Style(style.Wrap(true), style.TextColor(style.Palette.Danger))
}

func (v backupView) actions(options controls.DialogActionsOptions) {
	if v.recipe == nil {
		v.legacy.DialogActions(v.context, uikit.ScrollableDialog, options)
		return
	}
	ui.Row().Style(style.Width(style.Fill), style.Shrink(0), style.Gap(6), style.Wrap(true), style.Justify(style.End)).Children(func() {
		v.recipe.Button(v.context, controls.ButtonOptions{Label: options.CancelLabel}).Disabled(options.Busy).
			OnClick(options.OnCancel)
		v.recipe.Button(v.context, controls.ButtonOptions{Label: options.ConfirmLabel, Primary: true}).
			Disabled(func() bool { return options.Busy() || options.ConfirmDisabled() }).OnClick(options.OnConfirm)
	})
}
