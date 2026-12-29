package main

import (
	"context"
	"github.com/MoeForge/moego/json"
	"strings"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/dezirclip/clients/go/client"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/defaultapps"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/controls"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/patterns"
)

// The Host may scan installed applications for up to ten seconds before saving.
const nativeExternalApplicationTimeout = 15 * time.Second

func (n *nativeMain) defaultAppsSettings(c *ui.Context) {
	if n.applications.Phase() == defaultapps.Idle {
		n.loadApplications(false)
	}
	phase := nativeSettingsValue(n, n.applications.Phase)
	busy := nativeSettingsValue(n, func() bool { return n.mutating })
	ui.DynamicOn(phase.Get, func(current defaultapps.Phase) {
		switch current {
		case defaultapps.Loading:
			ui.Text(n.text("searching_apps")).Key("default-app-load-status").
				Style(s.TextColor(s.Palette.TextMuted), s.ColumnSpan(-1), nativeSettingReveal)
		case defaultapps.Failed:
			ui.Row().Key("default-app-load-error").
				Style(s.ColumnSpan(-1), s.Gap(6), s.Wrap(true), s.Align(s.Center), nativeSettingReveal).Children(func() {
				ui.Text(n.text("native_application_lookup_failed")).Style(s.TextColor(s.Palette.TextMuted), s.Wrap(true))
				ui.DynamicOn(busy.Get, func(disabled bool) {
					n.mainInputs().Button(c, controls.CommandOptions{Label: n.text("common_retry"), Disabled: disabled}).
						OnClick(func() { n.loadApplications(true) })
				})
			})
		}
	})
	labels := map[string]string{
		"text": n.text("type_text"), "rich_text": n.text("type_rich_text"), "image": n.text("type_image"),
		"video": n.text("type_video"), "code": n.text("type_code"), "url": n.text("type_url"),
	}
	for _, kind := range defaultapps.Kinds() {
		n.applicationSetting(c, kind, labels[kind])
	}
}

type nativeApplicationChoices struct {
	phase              defaultapps.Phase
	selected, textPath string
}

func (n *nativeMain) applicationSetting(c *ui.Context, kind, label string) {
	key := "app." + kind
	choices := nativeSettingsValue(n, func() nativeApplicationChoices {
		current := nativeApplicationChoices{phase: n.applications.Phase(), selected: n.displayedSetting(key, "")}
		if kind == "code" {
			current.textPath = n.displayedSetting("app.text", "")
		}
		return current
	})
	selected := nativeSettingsValue(n, func() string { return n.displayedSetting(key, "") })
	unavailable := nativeSettingsValue(n, func() bool { return n.preferenceUnavailable(key) || n.applicationSelectionPending() })
	kit := n.mainInputs()
	n.settingsForm().Row(c, patterns.FormRowOptions{Stacked: true, Last: kind == "url"}).Key(key).Children(func() {
		n.settingsForm().Label(c, strings.ToUpper(label)).Style(s.FontSize(11), s.Opacity(0.8), s.MarginBottom(8))
		ui.DynamicOn(choices.Get, func(current nativeApplicationChoices) {
			row := n.applications.Row(kind, current.selected, current.textPath,
				n.text("system_default"), n.text("default_app_follow_text"))
			options := make([]patterns.SelectOption, 0, len(row.Choices))
			for _, choice := range row.Choices {
				options = append(options, patterns.SelectOption{Value: choice.Value, Label: choice.Label})
			}
			kit.SearchSelect(c, patterns.SearchSelectOptions{
				Label: label, Placeholder: n.text("not_configured"), NoMatches: n.text("no_matching_apps"),
				Value: selected, Choices: options, DisabledWhen: unavailable.Get,
				OnChange: func(value string) {
					n.savePreference(key, value, nativeExternalApplicationTimeout, func(ctx context.Context, epoch uint64) error {
						return n.library.SetSetting(ctx, key, value, epoch)
					}, nil)
				},
			})
			if current.selected != "" {
				ui.Text(row.SavedName).Key("selected-application").
					Style(s.FontSize(10), s.TextColor(s.Palette.TextMuted), s.MarginTop(2), s.Wrap(true), nativeSettingReveal)
			}
		})
	})
}

func (n *nativeMain) applicationSelectionPending() bool {
	for _, kind := range defaultapps.Kinds() {
		if n.preferenceController.Pending("app." + kind) {
			return true
		}
	}
	return false
}

func (n *nativeMain) loadApplications(retry bool) {
	window := n.window
	if window == nil {
		return
	}
	read := n.applications.Begin(retry)
	if read == nil {
		return
	}
	// The first mount creates its bindings from the loading phase below.
	// Only the explicit retry needs to publish to already mounted controls.
	if retry {
		n.syncSettingsView()
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		var result defaultapps.Result
		apps, appsError := client.PackageTool(ctx, "installed-apps")
		if appsError == nil {
			appsError = json.Unmarshal(apps, &result.Installed)
		}
		result.ScanFailed = appsError != nil
		defaults, defaultsError := client.PackageTool(ctx, "default-apps")
		if defaultsError == nil {
			var system map[string]string
			if json.Unmarshal(defaults, &system) == nil {
				result.Defaults = system
			}
		}
		mygo.RunOnMain(func() {
			if n.window == window && !window.IsDestroyed() && n.applications.Complete(read, result) &&
				n.settingsPaneVisible("applications") {
				n.syncSettingsView()
			}
		})
	}()
}
