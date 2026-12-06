package main

import (
	"context"
	"encoding/json"

	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/dezirclip/clients/go/client"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/clitools"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/patterns"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/uikit"
)

func (n *nativeMain) cliSettings(c *ui.Context, kit uikit.Kit) {
	state := &n.cli
	if state.NeedsLoad() {
		n.runCLITool(clitools.Read)
	}
	info := state.Info()
	n.cliHeading(c, kit, n.text("dzc_cli"), n.text("dzc_cli_hint"))
	if info.Path != "" {
		cliValue(c, kit, n.text("cli_path"), profileDisplayPath(info.Path), true)
	}
	if info.Version != "" {
		cliValue(c, kit, n.text("cli_version"), info.Version, false)
	}
	status := n.cliStatus()
	kit.SettingsField(c.Key("cli-status"), uikit.SettingsFieldOptions{Detail: true}).MinHeight(34).ColumnSpan(-1).Children(func() {
		kit.SettingsDetailLabel(c, n.text("cli_path_status"))
		patterns.StatusActions(c, status.Value, status.Available, func() {
			if status.Action != "" && kit.CompactSettingsAction(c, status.Action, state.Busy()).Clicked() {
				status.Run()
			}
		})
	})
	if info.PathConflict && info.PathCLI != "" {
		cliValue(c, kit, n.text("cli_path_active_path"), profileDisplayPath(info.PathCLI), true)
		if info.PathVersion != "" {
			cliValue(c, kit, n.text("cli_path_active_version"), info.PathVersion, false)
		}
	}
	if notice := n.cliNotice(); notice != "" {
		kit.SettingsField(c.Key("cli-notice"), uikit.SettingsFieldOptions{Detail: true, Last: true}).ColumnSpan(-1).Children(func() {
			cliDetailText(c, notice).Role(ui.RoleStatus)
		})
	}
	n.cliHeading(c, kit, n.text("agent_skill"), n.text("agent_skill_hint"))
	n.cliGuide(c, kit, n.text("skill_cli"), "dzc-cli", profileDisplayPath(info.CLIGuide), clitools.OpenCLI)
	n.cliGuide(c, kit, n.text("skill_theme"), "dezirclip-theme", profileDisplayPath(info.ThemeGuide), clitools.OpenTheme)
}

func (n *nativeMain) cliHeading(c *ui.Context, kit uikit.Kit, title, description string) {
	kit.SettingsField(c.Key(title), uikit.SettingsFieldOptions{}).MinHeight(34).ColumnSpan(-1).Children(func() {
		kit.SettingsFieldLabel(c, title, n.settingsHelpLabel(title), description).Grow(1)
	})
}

func cliValue(c *ui.Context, kit uikit.Kit, label, value string, path bool) {
	row := kit.SettingsField(c.Key(label), uikit.SettingsFieldOptions{Detail: true}).MinHeight(34)
	if path {
		row.ColumnSpan(-1)
	}
	row.Children(func() {
		kit.SettingsDetailLabel(c, label)
		if path {
			ui.Column(c).Width(180).MaxWidthPercent(100).Grow(1.17).Shrink(0).Children(func() {
				cliDetailText(c, value).FillWidth().Tooltip(value).Selectable()
			})
			return
		}
		cliDetailText(c, value)
	})
}

func (n *nativeMain) cliGuide(c *ui.Context, kit uikit.Kit, label, fallback, path string, action clitools.Action) {
	open := n.text("open_skill_folder")
	kit.SettingsField(c.Key(fallback), uikit.SettingsFieldOptions{Detail: true}).MinHeight(34).ColumnSpan(-1).Children(func() {
		ui.Column(c).MinWidth(0).Grow(1).Children(func() {
			kit.SettingsLabel(c, label).Wrap()
			if path == "" {
				cliDetailText(c, fallback)
				return
			}
			cliDetailText(c, path).Tooltip(path).Selectable()
		})
		if kit.SettingsFolderAction(c, open+": "+label, open, !n.cli.CanOpen(action)).Clicked() {
			n.runCLITool(action)
		}
	})
}

func cliDetailText(c *ui.Context, value string) ui.Element {
	return ui.Text(c, value).FontSize(12).LineHeight(1.35).TextColor(c.Theme().TextMuted).Wrap()
}

type nativeCLIStatus struct {
	Value, Action string
	Available     bool
	Run           func()
}

func (n *nativeMain) cliStatus() nativeCLIStatus {
	var status nativeCLIStatus
	switch n.cli.Status() {
	case clitools.Loading:
		status.Value = n.text("processing")
	case clitools.Failed:
		status.Value = n.text("cli_info_load_failed")
		status.Action, status.Run = n.text("common_retry"), func() { n.runCLITool(clitools.Read) }
	case clitools.Conflict:
		status.Value = n.text("cli_path_other_copy_badge")
	case clitools.Ready:
		status.Value, status.Available = n.text("cli_path_ready_badge"), true
	case clitools.Registered:
		status.Value = n.text("cli_path_registered_badge")
	case clitools.Missing:
		status.Value = n.text("cli_path_missing_badge")
		status.Action, status.Run = n.text("add_to_path"), func() { n.runCLITool(clitools.Register) }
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
