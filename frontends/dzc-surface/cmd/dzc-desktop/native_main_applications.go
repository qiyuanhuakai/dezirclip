package main

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/dezirclip/clients/go/client"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/defaultapps"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/uikit"
)

// The Host may scan installed applications for up to ten seconds before saving.
const nativeExternalApplicationTimeout = 15 * time.Second

func (n *nativeMain) defaultAppsSettings(c *ui.Context) {
	if n.applications.Phase() == defaultapps.Idle {
		n.loadApplications(false)
	}
	if n.applications.Phase() == defaultapps.Loading {
		ui.Text(c.Key("default-app-load-status"), n.text("searching_apps")).TextColor(c.Theme().TextMuted).
			ColumnSpan(-1).Transition(nativeSettingReveal)
	} else if n.applications.Phase() == defaultapps.Failed {
		ui.Row(c.Key("default-app-load-error")).ColumnSpan(-1).Gap(6).Wrap().AlignItems(ui.Center).
			Transition(nativeSettingReveal).Children(func() {
			ui.Text(c, n.text("native_application_lookup_failed")).TextColor(c.Theme().TextMuted).Wrap()
			if n.mainKit().Button(c, uikit.ButtonOptions{Label: n.text("common_retry"), Disabled: n.mutating}).Clicked() {
				n.loadApplications(true)
			}
		})
	}
	labels := map[string]string{
		"text": n.text("type_text"), "rich_text": n.text("type_rich_text"), "image": n.text("type_image"),
		"video": n.text("type_video"), "code": n.text("type_code"), "url": n.text("type_url"),
	}
	for _, kind := range defaultapps.Kinds() {
		n.applicationSetting(c, kind, labels[kind])
	}
}

func (n *nativeMain) applicationSetting(c *ui.Context, kind, label string) {
	key := "app." + kind
	path := n.displayedSetting(key, "")
	selected := path
	row := n.applications.Row(kind, path, n.displayedSetting("app.text", ""),
		n.text("system_default"), n.text("default_app_follow_text"))
	options := make([]uikit.SelectOption, 0, len(row.Choices))
	for _, choice := range row.Choices {
		options = append(options, uikit.SelectOption{Value: choice.Value, Label: choice.Label})
	}
	kit := n.mainKit()
	kit.SettingsField(c.Key(key), uikit.SettingsFieldOptions{Stacked: true, Last: kind == "url"}).Children(func() {
		kit.SettingsLabel(c, strings.ToUpper(label)).FontSize(11).Opacity(0.8).Margin(0, 0, 8, 0)
		_, changed := kit.SearchSelect(c, uikit.SearchSelectOptions{
			Label: label, Placeholder: n.text("not_configured"), NoMatches: n.text("no_matching_apps"),
			Value: &selected, Choices: options, Disabled: n.preferenceUnavailable(key) || n.applicationSelectionPending(),
		})
		if path != "" {
			ui.Text(c.Key("selected-application"), row.SavedName).
				FontSize(10).TextColor(c.Theme().TextMuted).Margin(2, 0, 0).Wrap().
				Transition(ui.ElementTransition{Duration: nativeAppearanceMotion, Height: true,
					Enter: &ui.Motion{Collapse: true}, Exit: &ui.Motion{Collapse: true}})
		}
		if changed {
			n.savePreference(key, selected, nativeExternalApplicationTimeout, func(ctx context.Context, epoch uint64) error {
				return n.library.SetSetting(ctx, key, selected, epoch)
			}, nil)
		}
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
				window.Invalidate()
			}
		})
	}()
}
