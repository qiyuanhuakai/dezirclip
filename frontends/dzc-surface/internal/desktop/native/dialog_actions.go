package native

import (
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/controls"
)

func recipeDialogActions(c *ui.Context, kit controls.Kit, options controls.DialogActionsOptions) {
	ui.Row().Style(style.Width(style.Fill), style.Shrink(0), style.Gap(6), style.Wrap(true), style.Justify(style.End)).Children(func() {
		cancel := kit.Button(c, controls.ButtonOptions{Label: options.CancelLabel}).Disabled(options.Busy).
			OnClick(options.OnCancel)
		if options.FocusCancel {
			controls.RequestDialogFocus(cancel)
		}
		kit.Button(c, controls.ButtonOptions{Label: options.ConfirmLabel, Primary: true}).
			Disabled(func() bool { return options.Busy() || options.ConfirmDisabled() }).OnClick(options.OnConfirm)
	})
}

func recipeScrollableDialog(c *ui.Context, kit controls.Kit, open *ui.Signal[bool], options controls.DialogOptions, body, footer func()) {
	reservedHeight := float32(80)
	if options.CloseLabel != "" {
		reservedHeight = 100
	}
	kit.Scope(c).Children(func() {
		kit.DialogWithOptions(c, open, options, func() {
			ui.Column().Style(style.Width(style.Fill), style.Gap(8), style.MaxHeight(func() float32 {
				return max(0, c.Size().Get().Height-reservedHeight)
			})).Children(func() {
				ui.ScrollView().Style(style.Width(style.Fill), style.MinHeight(0), style.Shrink(1)).Children(body)
				footer()
			})
		})
	})
}
