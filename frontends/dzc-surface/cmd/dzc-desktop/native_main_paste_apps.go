package main

import (
	"context"
	"strings"
	"time"

	"github.com/MoeForge/moego/json"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/dezirclip/clients/go/client"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/pastemethod"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/controls"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/patterns"
)

type pasteAppList struct {
	choices []patterns.SelectOption
	pending bool
}

func pasteAppOptions(raw []byte) []patterns.SelectOption {
	var rows []struct{ ID, Name string }
	if json.Unmarshal(raw, &rows) != nil {
		return nil
	}
	var choices []patterns.SelectOption
	for _, app := range rows {
		if !pastemethod.ValidAppID(app.ID) {
			continue
		}
		label := app.ID
		if app.Name != "" && app.Name != app.ID {
			label = app.Name + " · " + app.ID
		}
		choices = append(choices, patterns.SelectOption{Label: label, Value: app.ID})
	}
	return choices
}

// Scope enumeration to the mounted clipboard pane. Choosing a method must
// not launch another helper or keep an application list in the resident.
func (n *nativeMain) runningPasteApps(c *ui.Context) (*ui.Signal[*pasteAppList], func()) {
	window := n.window
	list := ui.NewSignal(&pasteAppList{})
	lifetime, retire := context.WithCancel(context.Background())
	ui.OnCleanup(retire)
	refresh := func() {
		if lifetime.Err() != nil || list.Peek().pending || window == nil || n.window != window {
			return
		}
		list.Set(&pasteAppList{pending: true, choices: list.Peek().choices})
		go func() {
			ctx, cancel := context.WithTimeout(lifetime, 4*time.Second)
			defer cancel()
			raw, _ := client.PackageTool(ctx, "running-paste-apps")
			options := pasteAppOptions(raw)
			if lifetime.Err() != nil {
				return
			}
			window.Update(func() {
				if lifetime.Err() == nil && window == n.window && !window.IsDestroyed() {
					list.Set(&pasteAppList{choices: options})
				}
			})
		}()
	}
	if window != nil {
		c.Post(refresh)
	}
	return list, refresh
}

func (n *nativeMain) pasteApplicationSetting(c *ui.Context, apps *ui.Signal[*pasteAppList], refresh func(), locked bool, save func(string)) {
	form, kit, toolbar := n.settingsForm(), n.mainInputs(), n.mainToolbar()
	label := n.text("paste_app")
	manual, draft := ui.NewSignal(false), ui.NewSignal("")
	accept := func(value string) {
		if !locked && pastemethod.ValidAppID(value) {
			n.viewAction(func() { save(value) })()
		}
	}
	form.Row(c, patterns.FormRowOptions{Stacked: true}).Key("paste-application").Style(s.ColumnSpan(-1)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(6)).Children(func() {
			form.FieldLabel(c, label, n.settingsHelpLabel(label), n.text("paste_app_hint")).Style(s.Grow(1), s.MinWidth(0))
			ui.DynamicOn(func() bool { return apps.Get().pending }, func(pending bool) {
				toolbar.IconButton(c, controls.Glyph("RefreshCw"), n.text("paste_app_refresh"), false, pending || locked).OnClick(refresh)
			})
			ui.DynamicOn(manual.Get, func(editing bool) {
				icon, title := "Pencil", n.text("paste_app_manual")
				if editing {
					icon, title = "List", n.text("paste_app_choose")
				}
				toolbar.IconButton(c, controls.Glyph(icon), title, false, locked).OnClick(func() { manual.Set(!editing) })
			})
		})
		type editorMode struct{ manual, empty bool }
		ui.DynamicOn(func() editorMode {
			list := apps.Get()
			return editorMode{manual.Get(), !list.pending && len(list.choices) == 0}
		}, func(mode editorMode) {
			if mode.manual || mode.empty {
				if mode.empty {
					ui.Text(n.text("paste_app_empty")).Style(s.TextColor(s.Palette.TextMuted), s.FontSize(11), s.Wrap(true))
				}
				submit := func() { accept(strings.TrimSpace(draft.Peek())) }
				ui.Row().Style(s.Width(s.Fill), s.Gap(6), s.Align(s.Center)).Children(func() {
					kit.TextField(c, draft, n.text("paste_app_id")).OnSubmit(submit).Style(s.Grow(1), s.MinWidth(0), s.Width(0)).Disabled(func() bool { return locked })
					kit.Button(c, controls.CommandOptions{Label: n.text("paste_app_save"), Disabled: locked}).
						Disabled(func() bool { return locked || !pastemethod.ValidAppID(draft.Get()) }).OnClick(submit)
				})
				return
			}
			ui.DynamicOn(apps.Get, func(list *pasteAppList) {
				hint := n.text("paste_app_choose")
				if len(list.choices) == 0 {
					hint = n.text("common_loading")
				}
				kit.SearchSelect(c, patterns.SearchSelectOptions{
					Label: n.text("paste_app_choose"), Placeholder: hint, NoMatches: n.text("paste_app_no_match"),
					Value: ui.NewSignal(""), Choices: list.choices, Disabled: locked || list.pending,
					OnChange: accept,
				})
			})
		})
	})
}
