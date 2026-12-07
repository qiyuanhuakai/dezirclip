package main

import (
	"context"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/themefiles"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/internal/desktop/application"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/internal/model"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/uikit"
)

func (n *nativeMain) appearanceChanging() bool {
	return n.backgroundFiles.Busy() || n.themeFiles.Busy()
}

func (n *nativeMain) themeFileScope() themefiles.Scope {
	state := n.history.State()
	return themefiles.Scope{ServiceInstanceId: state.ServiceInstanceId, ExpectedEpoch: state.PrivacyEpoch}
}

func (n *nativeMain) themeSettings(c *ui.Context, kit uikit.Kit, width func() float32) {
	themes := model.BuiltinThemes()
	builtins := make([]uikit.SelectOption, 0, len(themes))
	for _, theme := range themes {
		builtins = append(builtins, uikit.SelectOption{Value: theme.ID, Label: n.text(theme.LabelKey)})
	}
	type importedChoices struct {
		choices [maxImportedThemes]uikit.SelectOption
		count   int
	}
	imported := nativeSettingsValue(n, func() importedChoices {
		var result importedChoices
		result.count = min(len(n.importedThemes), len(result.choices))
		for i, item := range n.importedThemes[:result.count] {
			result.choices[i] = uikit.SelectOption{Value: "custom:" + item.Id, Label: item.Name}
		}
		return result
	})
	active := nativeSettingsValue(n, func() string {
		value := n.theme
		if value == "" {
			value = model.DefaultBuiltinTheme
		}
		return n.displayedSetting("app.theme", value)
	})
	disabled := nativeSettingsValue(n, func() bool { return n.appearanceChanging() || n.preferenceUnavailable("app.theme") })
	full := func() bool { return imported.Get().count >= maxImportedThemes }
	applyToSelected := func(action themefiles.Action) {
		if selected := n.findImportedTheme(active.Peek()); selected != nil {
			n.changeThemeFile(action, themefiles.Target{ID: selected.Id, Name: selected.Name})
		}
	}
	options := uikit.ThemeManagerOptions{
		Label: n.text("visual_theme"), BuiltinLabel: n.text("theme_builtin", "Built-in themes"), ImportedLabel: n.text("theme_custom", "Imported themes"),
		Active: active.Get, Builtins: builtins, ImportDisabled: full, Disabled: disabled.Get,
		Imported: func() []uikit.SelectOption {
			value := imported.Get()
			return value.choices[:value.count]
		},
		ImportLabel: n.text("theme_import"), ExportLabel: n.text("theme_export"), RemoveLabel: n.text("theme_delete"),
		OnChange: func(value string) { n.saveSetting("app.theme", value) },
		OnImport: func() {
			n.changeThemeFile(themefiles.Import, themefiles.Target{})
		},
		OnExport: func() { applyToSelected(themefiles.Export) },
		OnRemove: func() { applyToSelected(themefiles.Remove) },
		LimitMessage: func() string {
			if full() {
				return n.text("theme_limit_reached")
			}
			return ""
		},
	}
	kit.SettingsThemeManager(c, width, options)
}

func (n *nativeMain) changeThemeFile(action themefiles.Action, selected themefiles.Target) {
	if n.appearanceChanging() || n.preferenceUnavailable("app.theme") || n.preferenceBusy(backgroundSetting) {
		return
	}
	request := n.themeFiles.Begin(action, selected, n.themeFileScope())
	if request == nil {
		return
	}
	n.notice = ""
	n.syncNativeView()
	session, window, library := n.session, n.window, n.library
	language := n.language()
	endDialog := n.shell.beginNativeDialog(window)
	go func() {
		path, confirmed, err := pickThemeFile(window, language, request.Action(), request.Target())
		endDialog()
		n.update(session, func() {
			if !n.themeFiles.BeginWrite(request, n.themeFileScope(), confirmed && err == nil) {
				result := themefiles.Result{}
				if err != nil {
					result.Notice = themefiles.DialogFailed
				}
				n.finishThemeFile(request, result, language)
				return
			}
			go func() {
				ctx, cancel := context.WithTimeout(session, 10*time.Second)
				defer cancel()
				result := request.Apply(ctx, path, themefiles.Effects{
					Import: func(ctx context.Context, path string, scope themefiles.Scope) (string, error) {
						imported, err := application.ImportThemeOwned(ctx, library.owner, path, scope)
						return imported.Id, err
					},
					Choose: func(ctx context.Context, value string, scope themefiles.Scope) error {
						return library.setSettingOwned(ctx, "app.theme", value, scope)
					},
					Export: func(ctx context.Context, id, path string, scope themefiles.Scope) error {
						return application.ExportThemeOwned(ctx, library.owner, id, path, scope)
					},
					Remove: func(ctx context.Context, id string, scope themefiles.Scope) error {
						return application.RemoveThemeOwned(ctx, library.owner, id, scope)
					},
				})
				n.update(session, func() { n.finishThemeFile(request, result, language) })
			}()
		})
	}()
}

func (n *nativeMain) finishThemeFile(request *themefiles.Request, result themefiles.Result, language nativeLanguage) {
	if !n.themeFiles.Finish(request, n.themeFileScope()) {
		return
	}
	if result.Refresh {
		n.refreshViewSettings()
	} else {
		n.readViewSettings()
	}
	n.notice = themeFileNotice(language, result.Notice)
}

func pickThemeFile(window *mygo.Window, language nativeLanguage, action themefiles.Action, selected themefiles.Target) (string, bool, error) {
	filters := []mygo.FileFilter{{Name: language.text("native_theme_filter"), Extensions: []string{"json"}}}
	switch action {
	case themefiles.Import:
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: window, Title: language.text("theme_import"), Filters: filters})
		if err != nil || len(paths) == 0 {
			return "", false, err
		}
		return paths[0], true, nil
	case themefiles.Export:
		path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{
			Parent: window, Title: language.text("theme_export"), DefaultPath: selected.ID + ".json", Filters: filters,
		})
		return path, path != "", err
	case themefiles.Remove:
		result, err := mygo.Dialog.Message(mygo.MessageOptions{
			Parent: window, Title: selected.Name, Type: mygo.MessageWarning, Message: language.text("theme_delete_confirm"),
			Buttons: []string{language.text("native_remove"), language.text("common_cancel")}, DefaultButton: 1, CancelButton: 1,
		})
		return "", result.Button == 0, err
	}
	return "", false, nil
}

func themeFileNotice(language nativeLanguage, notice themefiles.Notice) string {
	switch notice {
	case themefiles.DialogFailed:
		return language.text("theme_operation_failed", "Could not open the theme dialog.")
	case themefiles.ImportFailed:
		return language.text("theme_operation_failed", "Could not import the theme.")
	case themefiles.ApplyFailed:
		return language.text("native_theme_apply_failed")
	case themefiles.ExportFailed:
		return language.text("theme_operation_failed", "Could not export the theme.")
	case themefiles.RemoveFailed:
		return language.text("theme_operation_failed", "Could not remove the theme.")
	case themefiles.Imported:
		return language.text("native_theme_applied")
	case themefiles.Exported:
		return language.text("theme_exported", "Theme exported.")
	case themefiles.Removed:
		return language.text("native_theme_removed")
	default:
		return ""
	}
}
