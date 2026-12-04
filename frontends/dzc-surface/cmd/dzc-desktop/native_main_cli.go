package main

import (
	"context"
	"encoding/json"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/dezirclip/clients/go/client"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/patterns"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/uikit"
)

type nativeCLIInfo struct {
	Path              string `json:"cli_path"`
	Version           string `json:"cli_version"`
	CLIGuide          string `json:"skill_path"`
	ThemeGuide        string `json:"theme_skill_path"`
	OnPath            bool   `json:"cli_on_path"`
	RegisteredForUser bool   `json:"cli_registered_for_user"`
	PathCLI           string `json:"path_cli_path"`
	PathVersion       string `json:"path_cli_version"`
	PathConflict      bool   `json:"cli_path_conflict"`
}

type nativeCLIPathResult struct {
	PathEntry           string `json:"path_entry"`
	AlreadyLinked       bool   `json:"already_linked"`
	RequiresNewTerminal bool   `json:"requires_new_terminal"`
}

type nativeCLISettings struct {
	info       *nativeCLIInfo
	pending    string
	loadFailed bool
	notice     string
}

func (n *nativeMain) cliSettings(c *ui.Context, kit uikit.Kit) {
	state := &n.cli
	if state.info == nil && !state.loadFailed && state.pending == "" {
		n.runCLITool("info")
	}
	var info nativeCLIInfo
	if state.info != nil {
		info = *state.info
	}
	n.cliHeading(c, kit, n.text("dzc_cli"), n.text("dzc_cli_hint"))
	if info.Path != "" {
		cliValue(c, kit, n.text("cli_path"), profileDisplayPath(info.Path), true)
	}
	if info.Version != "" {
		cliValue(c, kit, n.text("cli_version"), info.Version, false)
	}
	status := n.cliStatus(info)
	kit.SettingsField(c.Key("cli-status"), uikit.SettingsFieldOptions{Detail: true}).MinHeight(34).ColumnSpan(-1).Children(func() {
		kit.SettingsDetailLabel(c, n.text("cli_path_status"))
		patterns.StatusActions(c, status.Value, status.Available, func() {
			if status.Action != "" && kit.CompactSettingsAction(c, status.Action, state.pending != "").Clicked() {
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
	if state.notice != "" {
		kit.SettingsField(c.Key("cli-notice"), uikit.SettingsFieldOptions{Detail: true, Last: true}).ColumnSpan(-1).Children(func() {
			cliDetailText(c, state.notice).Role(ui.RoleStatus)
		})
	}
	n.cliHeading(c, kit, n.text("agent_skill"), n.text("agent_skill_hint"))
	n.cliGuide(c, kit, n.text("skill_cli"), "dzc-cli", profileDisplayPath(info.CLIGuide), "open-cli-guide")
	n.cliGuide(c, kit, n.text("skill_theme"), "dezirclip-theme", profileDisplayPath(info.ThemeGuide), "open-theme-guide")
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

func (n *nativeMain) cliGuide(c *ui.Context, kit uikit.Kit, label, fallback, path, action string) {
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
		if kit.SettingsFolderAction(c, open+": "+label, open, path == "" || n.cli.pending != "").Clicked() {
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

func (n *nativeMain) cliStatus(info nativeCLIInfo) nativeCLIStatus {
	state := &n.cli
	var status nativeCLIStatus
	switch {
	case state.pending == "info":
		status.Value = n.text("processing")
	case state.loadFailed:
		status.Value = n.text("cli_info_load_failed")
		status.Action, status.Run = n.text("common_retry"), func() { n.runCLITool("info") }
	case info.PathConflict:
		status.Value = n.text("cli_path_other_copy_badge")
	case info.OnPath:
		status.Value, status.Available = n.text("cli_path_ready_badge"), true
	case info.RegisteredForUser:
		status.Value = n.text("cli_path_registered_badge")
	case info.Path != "":
		status.Value = n.text("cli_path_missing_badge")
		status.Action, status.Run = n.text("add_to_path"), func() { n.runCLITool("add-to-path") }
		if state.pending == "add-to-path" {
			status.Action = n.text("processing")
		}
	default:
		status.Value = n.text("cli_path_not_found_badge")
	}
	return status
}

func (n *nativeMain) runCLITool(action string) {
	window := n.window
	if window == nil || n.cli.pending != "" {
		return
	}
	n.cli.pending = action
	if action == "add-to-path" {
		n.cli.notice = ""
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		var result *nativeCLIPathResult
		var info *nativeCLIInfo
		var actionErr, infoErr error
		if action != "info" {
			raw, err := client.PackageTool(ctx, action)
			actionErr = err
			if err == nil && action == "add-to-path" {
				actionErr = json.Unmarshal(raw, &result)
				if result == nil && actionErr == nil {
					actionErr = client.ErrProtocol
				}
			}
		}
		readInfo := action == "info" || action == "add-to-path" && actionErr == nil
		if readInfo {
			info, infoErr = readNativeCLIInfo(ctx)
		}
		window.Update(func() {
			if window.IsDestroyed() {
				return
			}
			n.cli.pending = ""
			if readInfo {
				n.cli.loadFailed = infoErr != nil
				if !n.cli.loadFailed {
					n.cli.info = info
				}
			}
			n.finishCLITool(action, result, actionErr)
		})
	}()
}

func readNativeCLIInfo(ctx context.Context) (*nativeCLIInfo, error) {
	raw, err := client.PackageTool(ctx, "info")
	if err != nil {
		return nil, err
	}
	var info *nativeCLIInfo
	if err := json.Unmarshal(raw, &info); err != nil {
		return nil, err
	}
	if info == nil {
		return nil, client.ErrProtocol
	}
	return info, nil
}

func (n *nativeMain) finishCLITool(action string, result *nativeCLIPathResult, err error) {
	switch {
	case action == "add-to-path" && err != nil:
		n.cli.notice = n.text("cli_path_add_failed") + " " + err.Error()
	case action == "add-to-path":
		message := n.text("cli_path_added")
		if result.AlreadyLinked {
			message = n.text("cli_path_already_linked")
		} else if result.RequiresNewTerminal {
			message = n.text("cli_path_added_restart")
		}
		n.cli.notice = message + " " + profileDisplayPath(result.PathEntry)
	case err != nil:
		n.cli.notice = n.text("open_skill_folder_failed") + " " + err.Error()
	}
}
