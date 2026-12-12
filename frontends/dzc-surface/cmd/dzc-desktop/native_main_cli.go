package main

import (
	"context"
	"encoding/json"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/dezirclip/clients/go/client"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/clitools"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/patterns"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/uikit"
)

func (n *nativeMain) cliSettings(c *ui.Context, kit uikit.Kit) {
	if n.cli.NeedsLoad() {
		n.runCLITool(clitools.Read)
	}
	info := nativeSettingsValue(n, n.cli.Info)
	n.cliHeading(c, n.text("dzc_cli"), n.text("dzc_cli_hint"))
	ui.Show(func() bool { return info.Get().Path != "" }, func() {
		n.cliValue(c, kit, n.text("cli_path"), func() string { return profileDisplayPath(info.Get().Path) }, true)
	})
	ui.Show(func() bool { return info.Get().Version != "" }, func() {
		n.cliValue(c, kit, n.text("cli_version"), func() string { return info.Get().Version }, false)
	})
	status := nativeSettingsValue(n, n.cliStatus)
	busy := nativeSettingsValue(n, n.cli.Busy)
	n.settingsForm().Row(c, patterns.FormRowOptions{Detail: true}).Key("cli-status").
		Style(s.MinHeight(34), s.ColumnSpan(-1)).Children(func() {
		kit.SettingsDetailLabel(c, n.text("cli_path_status"))
		ui.DynamicOn(status.Get, func(current nativeCLIStatus) {
			patterns.StatusActions(current.Value, current.Available, func() {
				if current.Action == "" {
					return
				}
				ui.DynamicOn(busy.Get, func(disabled bool) {
					kit.CompactSettingsAction(c, current.Action, disabled).
						OnClick(func() { n.runCLITool(current.Operation) })
				})
			})
		})
	})
	ui.Show(func() bool {
		current := info.Get()
		return current.PathConflict && current.PathCLI != ""
	}, func() {
		n.cliValue(c, kit, n.text("cli_path_active_path"), func() string { return profileDisplayPath(info.Get().PathCLI) }, true)
		ui.Show(func() bool { return info.Get().PathVersion != "" }, func() {
			n.cliValue(c, kit, n.text("cli_path_active_version"), func() string { return info.Get().PathVersion }, false)
		})
	})
	notice := nativeSettingsValue(n, n.cliNotice)
	ui.Show(func() bool { return notice.Get() != "" }, func() {
		n.settingsForm().Row(c, patterns.FormRowOptions{Detail: true, Last: true}).Key("cli-notice").
			Style(s.ColumnSpan(-1)).Children(func() { cliDetailText(notice.Get).Role(ui.RoleStatus) })
	})
	n.cliHeading(c, n.text("agent_skill"), n.text("agent_skill_hint"))
	n.cliGuide(c, kit, n.text("skill_cli"), "dzc-cli", func() string { return profileDisplayPath(info.Get().CLIGuide) }, clitools.OpenCLI)
	n.cliGuide(c, kit, n.text("skill_theme"), "dezirclip-theme", func() string { return profileDisplayPath(info.Get().ThemeGuide) }, clitools.OpenTheme)
}

func (n *nativeMain) cliHeading(c *ui.Context, title, description string) {
	n.settingsForm().Row(c, patterns.FormRowOptions{}).Key(title).Style(s.MinHeight(34), s.ColumnSpan(-1)).Children(func() {
		n.settingsForm().FieldLabel(c, title, n.settingsHelpLabel(title), description).Style(s.Grow(1))
	})
}

func (n *nativeMain) cliValue(c *ui.Context, kit uikit.Kit, label string, value func() string, path bool) {
	row := n.settingsForm().Row(c, patterns.FormRowOptions{Detail: true}).Key(label).Style(s.MinHeight(34))
	if path {
		row.Style(s.ColumnSpan(-1))
	}
	row.Children(func() {
		kit.SettingsDetailLabel(c, label)
		if path {
			ui.Column().Style(s.Width(180), s.MaxWidth(s.Percent(100)), s.Grow(1.17), s.NoShrink(true)).Children(func() {
				cliDetailText(value).Style(s.Width(s.Fill)).Tooltip(value).Selectable()
			})
			return
		}
		cliDetailText(value)
	})
}

func (n *nativeMain) cliGuide(c *ui.Context, kit uikit.Kit, label, fallback string, path func() string, action clitools.Action) {
	open := n.text("open_skill_folder")
	unavailable := nativeSettingsValue(n, func() bool { return !n.cli.CanOpen(action) })
	n.settingsForm().Row(c, patterns.FormRowOptions{Detail: true}).Key(fallback).
		Style(s.MinHeight(34), s.ColumnSpan(-1)).Children(func() {
		ui.Column().Style(s.MinWidth(0), s.Grow(1)).Children(func() {
			n.settingsForm().Label(c, label).Style(s.Wrap(true))
			ui.Show(func() bool { return path() != "" }, func() {
				cliDetailText(path).Tooltip(path).Selectable()
			}, func() { cliDetailText(func() string { return fallback }) })
		})
		ui.DynamicOn(unavailable.Get, func(disabled bool) {
			kit.SettingsFolderAction(c, open+": "+label, open, disabled).OnClick(func() { n.runCLITool(action) })
		})
	})
}

func cliDetailText(value func() string) ui.Element {
	return ui.Text(value).Style(s.FontSize(12), s.LineHeight(1.35), s.TextColor(s.Palette.TextMuted), s.Wrap(true))
}

type nativeCLIStatus struct {
	Value, Action string
	Available     bool
	Operation     clitools.Action
}

func (n *nativeMain) cliStatus() nativeCLIStatus {
	var status nativeCLIStatus
	switch n.cli.Status() {
	case clitools.Loading:
		status.Value = n.text("processing")
	case clitools.Failed:
		status.Value = n.text("cli_info_load_failed")
		status.Action, status.Operation = n.text("common_retry"), clitools.Read
	case clitools.Conflict:
		status.Value = n.text("cli_path_other_copy_badge")
	case clitools.Ready:
		status.Value, status.Available = n.text("cli_path_ready_badge"), true
	case clitools.Registered:
		status.Value = n.text("cli_path_registered_badge")
	case clitools.Missing:
		status.Value = n.text("cli_path_missing_badge")
		status.Action, status.Operation = n.text("add_to_path"), clitools.Register
		if n.cli.Registering() {
			status.Action = n.text("processing")
		}
	case clitools.NotFound:
		status.Value = n.text("cli_path_not_found_badge")
	}
	return status
}

func (n *nativeMain) cliNotice() string {
	notice := n.cli.Notice()
	switch notice.Kind {
	case clitools.PathAdded:
		return n.text("cli_path_added") + " " + profileDisplayPath(notice.Detail)
	case clitools.PathAlreadyLinked:
		return n.text("cli_path_already_linked") + " " + profileDisplayPath(notice.Detail)
	case clitools.PathRequiresTerminal:
		return n.text("cli_path_added_restart") + " " + profileDisplayPath(notice.Detail)
	case clitools.RegistrationFailed:
		return n.text("cli_path_add_failed") + " " + notice.Detail
	case clitools.GuideFailed:
		return n.text("open_skill_folder_failed") + " " + notice.Detail
	default:
		return ""
	}
}

func (n *nativeMain) runCLITool(action clitools.Action) {
	window := n.window
	if window == nil {
		return
	}
	request := n.cli.Begin(action)
	if request == nil {
		return
	}
	n.syncSettingsView()
	go func() {
		result := clitools.Execute(context.Background(), request, clitools.Operations{
			Read: readNativeCLIInfo,
			Register: func(ctx context.Context) (clitools.PathResult, error) {
				return readCLIToolResult[clitools.PathResult](ctx, clitools.Register)
			},
			Open: func(ctx context.Context, action clitools.Action) error {
				_, err := client.PackageTool(ctx, string(action))
				return err
			},
		})
		window.Update(func() {
			if !window.IsDestroyed() {
				n.cli.Complete(request, result)
				n.syncSettingsView()
			}
		})
	}()
}

func readNativeCLIInfo(ctx context.Context) (*clitools.Info, error) {
	info, err := readCLIToolResult[clitools.Info](ctx, clitools.Read)
	return &info, err
}

func readCLIToolResult[T any](ctx context.Context, action clitools.Action) (T, error) {
	var result T
	raw, err := client.PackageTool(ctx, string(action))
	if err != nil {
		return result, err
	}
	var decoded *T
	if err := json.Unmarshal(raw, &decoded); err != nil {
		return result, err
	}
	if decoded == nil {
		return result, client.ErrProtocol
	}
	return *decoded, nil
}
