package main

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/themefiles"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/internal/desktop/application"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/internal/model"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/controls"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/desktop"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/paint"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/patterns"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/theme"
)

func (n *nativeMain) appearanceChanging() bool {
	return n.backgroundFiles.Busy() || n.themeFiles.Busy()
}

func (n *nativeMain) themeFileScope() themefiles.Scope {
	state := n.history.State()
	return themefiles.Scope{ServiceInstanceId: state.ServiceInstanceId, ExpectedEpoch: state.PrivacyEpoch}
}

// Persist only ids. Display names are supplied by theme authors and may
// coincide with another imported theme or a translated built-in name.
type themeCatalog struct {
	choices [maxImportedThemes]patterns.SelectOption
	count   int
}

func (n *nativeMain) themeCatalog() themeCatalog {
	var result themeCatalog
	result.count = min(len(n.importedThemes), len(result.choices))
	for i, item := range n.importedThemes[:result.count] {
		result.choices[i] = patterns.SelectOption{Value: "custom:" + item.Id, Label: item.Name}
	}
	return result
}

func (n *nativeMain) themeChoices(catalog themeCatalog) []patterns.SelectOption {
	themes := model.BuiltinThemes()
	choices := make([]patterns.SelectOption, 0, len(themes)+catalog.count)
	names := make(map[string]int)
	for _, theme := range themes {
		label := n.text(theme.LabelKey)
		choices = append(choices, patterns.SelectOption{Value: theme.ID, Label: label})
		names[label]++
	}
	for _, choice := range catalog.choices[:catalog.count] {
		names[choice.Label]++
	}
	for _, choice := range catalog.choices[:catalog.count] {
		if names[choice.Label] > 1 {
			choice.Label += " · " + strings.TrimPrefix(choice.Value, "custom:")
		}
		choices = append(choices, choice)
	}
	return choices
}

func (n *nativeMain) themeSettings(c *ui.Context) {
	form := n.settingsForm()
	catalog := nativeSettingsValue(n, n.themeCatalog)
	active := nativeSettingsValue(n, func() string {
		value := n.theme
		if value == "" {
			value = model.DefaultBuiltinTheme
		}
		return n.displayedSetting("app.theme", value)
	})
	disabled := nativeSettingsValue(n, func() bool { return n.appearanceChanging() || n.preferenceUnavailable("app.theme") })
	full := func() bool { return catalog.Get().count >= maxImportedThemes }
	manage := ui.NewSignal(false)
	ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(7), style.Wrap(true)).Children(func() {
		form.Label(c, n.text("visual_theme")).Style(style.Grow(1), style.NoShrink(true))
		section := ui.CollapsibleBase(manage)
		section.Trigger.Label(n.text("theme_manage")).Key("theme-manage").FocusRing(true).
			Style(style.Height(30), style.Gap(4), style.Align(style.Center), style.PaddingX(5), style.Radius(3),
				style.Cursor(style.CursorPointer), style.TextColor(style.Palette.Accent), style.Hover(style.Background(style.Palette.Selection))).Children(func() {
			ui.Text(n.text("theme_manage")).Style(style.FontSize(13), style.FontWeight(600)).PassThrough(true)
			up, down := controls.Glyph("ChevronRight"), controls.Glyph("ChevronDown")
			ui.Icon(func() *ui.SVG {
				if manage.Get() {
					return down
				}
				return up
			}).Style(style.Width(14), style.Height(14)).PassThrough(true)
		})
		form.Action(c, n.text("theme_import"), controls.Glyph("Plus"), false).
			Disabled(func() bool { return disabled.Get() || full() }).
			Tooltip(func() string {
				if full() {
					return n.text("theme_limit_reached")
				}
				return ""
			}).
			OnClick(func() { n.changeThemeFile(themefiles.Import, themefiles.Target{}) })
		ui.Row().Style(style.Width(style.Percent(100)), style.Gap(8), style.Align(style.Center), style.Wrap(true)).Children(func() {
			ui.Box().Style(style.Basis(142), style.Grow(1), style.MinWidth(0)).Children(func() {
				ui.DynamicOn(catalog.Get, func(items themeCatalog) {
					n.themePicker(c, items, active, disabled.Get, n.selectTheme)
				})
			})
			n.layoutSetting(c)
		})
		section.Panel(func(panel ui.Element) {
			panel.Style(style.Width(style.Percent(100)), style.Gap(7)).Role(ui.RoleGroup).Label(n.text("theme_manage"))
			section.Trigger.Controls(panel)
			ui.DynamicOn(active.Get, func(selection string) {
				if n.findImportedTheme(selection) != nil {
					n.selectedThemeActions(c, selection, disabled.Get)
				}
			})
			n.layoutSummary(c)
			ui.DynamicOn(catalog.Get, func(items themeCatalog) {
				n.platformHint("theme-count", fmt.Sprintf("%s %d   ·   %s %d/%d", n.text("theme_builtin"), len(model.BuiltinThemes()), n.text("theme_custom"), items.count, maxImportedThemes))
				if items.count >= maxImportedThemes {
					n.platformHint("theme-limit", n.text("theme_limit_reached"))
				} else {
					n.platformHint("theme-limit", n.text("theme_custom_hint"))
				}
			})
		})
	})
	n.themeMaterialHint(manage.Get)
}

func (n *nativeMain) themePicker(c *ui.Context, items themeCatalog, active *ui.Signal[string], disabled func() bool, choose func(string)) {
	n.themePickerInputs().SearchSelect(c, patterns.SearchSelectOptions{
		Label: n.text("visual_theme"), Placeholder: n.text("theme_select"),
		NoMatches: n.text("theme_no_match"), Choices: n.themeChoices(items),
		Value: active, DisabledWhen: disabled, OnChange: choose,
	}).Key("theme-picker").Tooltip(n.text("theme_select"))
}

// The default desktop Remove button takes its ink from MyGo's light
// palette. A V3 skin supplies a matching danger color for each mode.
// Resolve this small action group only while its disclosure is open.
func (n *nativeMain) themeActionForm(c *ui.Context) *patterns.Form {
	if active := n.importedTheme; active != nil && active.skin != nil {
		appearance, err := active.skin.Appearance(n.mode)
		if kit, ok := n.builtinRecipeKit(); ok && err == nil {
			look := appearance.Form()
			ink := kit.Theme(c).Danger
			look.Remove.Text = [4]uint8{ink.R, ink.G, ink.B, ink.A}
			opts := n.desktopOptions()
			return patterns.NewForm(look, opts.InterfaceFont, opts.SurfaceOpacity).WithRecipe(&kit)
		}
	}
	return n.settingsForm()
}

func (n *nativeMain) selectedThemeActions(c *ui.Context, selection string, disabled func() bool) {
	apply := func(action themefiles.Action) {
		if selected := n.findImportedTheme(selection); selected != nil && selection == n.theme {
			b, _ := bundleFor(selected)
			n.changeThemeFile(action, themefiles.Target{ID: selected.Id, Name: selected.Name, Format: b.Format})
		}
	}
	form := n.themeActionForm(c)
	ui.Row().Style(style.Width(style.Fill), style.Wrap(true), style.Gap(8)).Children(func() {
		form.Action(c, n.text("theme_export"), nil, false).Disabled(disabled).OnClick(func() { apply(themefiles.Export) })
		form.RemoveButton(c, n.text("theme_delete"), false, false).Disabled(disabled).OnClick(func() { apply(themefiles.Remove) })
	})
	n.platformHint("export-compatibility", n.text("theme_export_reader"))
}

func (n *nativeMain) themeMaterialHint(expanded func() bool) {
	if material := n.materialInfo; material != nil {
		ui.DynamicOn(material.Get, func(r desktop.MaterialReport) {
			if r.Requested == "" {
				return
			}
			name := func(token string) string {
				switch token {
				case "mica":
					return n.text("theme_mica")
				case "acrylic":
					return n.text("theme_acrylic")
				case "liquid-glass":
					return n.text("theme_liquid_glass")
				case "opaque":
					return n.text("material_opaque")
				case "blur":
					return n.text("material_blur")
				case "mygo-glass":
					return n.text("material_mygo_glass")
				case "host-glass":
					return n.text("material_host_glass")
				case "image-blur":
					return n.text("material_image_blur")
				case "tint":
					return n.text("material_tint")
				case "vibrancy":
					return n.text("material_vibrancy")
				default:
					return token
				}
			}
			text := n.text("material_history") + " · " + name(r.Requested)
			if r.Requested != r.Effective {
				text += " → " + name(r.Effective)
				switch r.Reason {
				case "window-shape":
					text += " · " + n.text("material_contour")
				case "accessibility":
					text += " · " + n.text("material_accessibility")
				case "image-background", "image-blur-unavailable":
					text += " · " + n.text("material_image")
				case "material-unavailable", "appkit-material":
					text += " · " + n.text("material_unavailable")
				}
			}
			if r.Requested != r.Effective {
				n.platformHint("material-current", text)
			} else {
				ui.Show(expanded, func() { n.platformHint("material-current", text) })
			}
		})
	}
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
	session, window := n.session, n.window
	language := n.language()
	endDialog := n.shell.beginNativeDialog(window)
	go func() {
		path, confirmed, err := pickThemeFile(window, language, request.Action(), request.Target())
		endDialog()
		n.update(session, func() {
			if !confirmed || err != nil || !n.themeFiles.Current(request, n.themeFileScope()) {
				result := themefiles.Result{}
				if err != nil {
					result.Notice = themefiles.DialogFailed
				}
				n.finishThemeFile(request, result, language)
				return
			}
			if request.Action() == themefiles.Import {
				n.inspectThemeFile(request, path, language)
				return
			}
			n.applyThemeFile(request, path, nil, language)
		})
	}()
}

type nativeThemeFilePreview struct {
	request    *themefiles.Request
	path       string
	inspection protocol.ThemeInspection
	recipe     controls.CompiledTheme
	skin       *desktop.Skin
}

func (n *nativeMain) inspectThemeFile(request *themefiles.Request, path string, language nativeLanguage) {
	session, library, scope := n.session, n.library, n.themeFileScope()
	go func() {
		ctx, cancel := context.WithTimeout(session, 10*time.Second)
		defer cancel()
		inspection, err := application.InspectThemeOwned(ctx, library.owner, path, scope)
		preview := &nativeThemeFilePreview{request: request, path: path, inspection: inspection}
		if err == nil && inspection.Theme.Version >= 2 {
			var ready *nativeTheme
			ready, err = compileLocalTheme(&inspection.Theme, path, paint.Options{})
			if err == nil {
				preview.recipe, preview.skin = *ready.recipe, ready.skin
			}
		}
		n.update(session, func() {
			if !n.themeFiles.Current(request, n.themeFileScope()) || !n.settingsPaneVisible("appearance") {
				n.finishThemeFile(request, themefiles.Result{}, language)
				return
			}
			if err != nil {
				n.finishThemeFile(request, themefiles.Result{Notice: themefiles.ImportFailed}, language)
				return
			}
			if inspection.Theme.Version >= 2 {
				n.themePreview = preview
				n.syncNativeView()
				return
			}
			n.applyThemeFile(request, path, &inspection.Sha256, language)
		})
	}()
}

func (n *nativeMain) applyThemeFile(request *themefiles.Request, path string, digest *string, language nativeLanguage) {
	if !n.themeFiles.BeginWrite(request, n.themeFileScope(), true) {
		n.finishThemeFile(request, themefiles.Result{}, language)
		return
	}
	session, library := n.session, n.library
	go func() {
		ctx, cancel := context.WithTimeout(session, 10*time.Second)
		defer cancel()
		result := request.Apply(ctx, path, themefiles.Effects{
			Import: func(ctx context.Context, path string, scope themefiles.Scope) (string, error) {
				imported, err := application.ImportInspectedThemeOwned(ctx, library.owner, path, scope, digest)
				return imported.Id, err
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
}

func (n *nativeMain) answerThemeFilePreview(preview *nativeThemeFilePreview, accepted bool) {
	if n.themePreview != preview {
		return
	}
	n.themePreview = nil
	n.syncNativeView()
	if accepted {
		n.applyThemeFile(preview.request, preview.path, &preview.inspection.Sha256, n.language())
	} else {
		n.finishThemeFile(preview.request, themefiles.Result{}, n.language())
	}
}

func (n *nativeMain) drawThemeFilePreview(c *ui.Context, preview *nativeThemeFilePreview) {
	mode := n.mode
	if mode != "dark" {
		mode = "light"
	}
	kit, _ := preview.recipe.Kit(mode)
	light, _ := preview.recipe.Kit("light")
	dark, _ := preview.recipe.Kit("dark")
	open := ui.NewSignal(true)
	kit.Scope(c).Children(func() {
		kit.Dialog(c, open, preview.inspection.Theme.Name, func() {
			for _, sample := range []struct {
				kit         controls.Kit
				mode, label string
			}{{light, "light", n.text("theme_preview_light")}, {dark, "dark", n.text("theme_preview_dark")}} {
				sample.kit.Scope(c).Children(func() {
					sample.kit.Card(c).Children(func() {
						if preview.skin != nil {
							if scoped, err := desktop.FromSkin(*preview.skin, sample.mode, theme.Select(sample.mode), desktop.Options{}, nil); err == nil {
								scoped.Form().Toggle(c, ui.NewSignal(true), sample.label)
								return
							}
						}
						ui.Text(sample.label)
					})
				})
			}
			ui.Row().Style(style.Gap(8)).Children(func() {
				kit.Button(c, controls.ButtonOptions{Label: n.text("common_cancel")}).
					OnClick(n.viewAction(func() { n.answerThemeFilePreview(preview, false) }))
				kit.Button(c, controls.ButtonOptions{Label: n.text("theme_import"), Primary: true}).
					OnClick(n.viewAction(func() { n.answerThemeFilePreview(preview, true) }))
			})
		})
	})
	ui.Watch(open.Get, func(visible, _ bool) {
		if !visible {
			n.answerThemeFilePreview(preview, false)
		}
	})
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
	filters := []mygo.FileFilter{{Name: language.text("native_theme_filter"), Extensions: []string{"json", "dzctheme", "dezirotheme"}}}
	switch action {
	case themefiles.Import:
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: window, Title: language.text("theme_import"), Filters: filters})
		if err != nil || len(paths) == 0 {
			return "", false, err
		}
		return paths[0], true, nil
	case themefiles.Export:
		ext := "theme.json"
		if selected.Format == "dzctheme" || selected.Format == "dezirotheme" {
			ext = selected.Format
			filters[0].Extensions = []string{ext}
		} else {
			filters[0].Extensions = []string{"json"}
		}
		path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{
			Parent: window, Title: language.text("theme_export"), DefaultPath: selected.ID + "." + ext, Filters: filters,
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
		return language.text("theme_imported")
	case themefiles.Exported:
		return language.text("theme_exported", "Theme exported.")
	case themefiles.Removed:
		return language.text("native_theme_removed")
	default:
		return ""
	}
}

func (n *nativeMain) selectTheme(selection string) {
	if selection == n.theme || n.appearanceChanging() || n.preferenceUnavailable("app.theme") {
		return
	}
	staged := &stagedTheme{entry: resolveThemePackage(n.importedThemes, selection)}
	if staged.entry == nil {
		return
	}
	state, library := n.history.State(), n.library
	n.savePreparedPreference("app.theme", selection, 15*time.Second, func(ctx context.Context, epoch uint64) error {
		if err := staged.compile(ctx, library.owner, state); err != nil {
			return err
		}
		return library.SetSetting(ctx, "app.theme", selection, epoch)
	}, staged, func(err error) {
		if err != nil {
			n.notice = n.text("theme_select_failed")
		}
	})
}
