package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/dezirclip/clients/go/client"
	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/internal/buildinfo"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/internal/desktop/platform"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/uikit"
)

type nativeUpdater struct {
	channel              string
	automatic, notesOpen bool
	confirm              bool
	startingInstall      bool
	checking             bool
	generation           uint64
	result               nativeUpdateResult
	err, installErr      error
	checked              time.Time
	install              nativeInstallProgress
}

type nativeInstallPhase uint8

const (
	updateNotInstalling nativeInstallPhase = iota
	updateDownloading
	updateVerified
	updateInstalling
)

type nativeInstallProgress struct {
	Phase             nativeInstallPhase
	Downloaded, Total int64
}

type residentUpdateStatus struct {
	Progress nativeInstallProgress
	Failure  string
}

type nativeUpdateResult struct {
	Channel, CurrentVersion, ChannelVersion, Status string
	Available                                       *struct {
		Version, Notes, ReleaseURL string
		Artifact                   *mygoArtifact
	}
	UnpublishedChannels           []string
	installTarget, installSupport string
}

type nativeUpdateCheck struct {
	Result  nativeUpdateResult
	Checked time.Time
	Failure string
}

const nativeUpdateInterval = 24 * time.Hour

func (u *nativeUpdater) keepWindow() bool {
	return u.startingInstall
}

func (u *nativeUpdater) installing() bool {
	return u.startingInstall || u.install.Phase != updateNotInstalling
}

var (
	preReleaseVersion = regexp.MustCompile(`^\d+\.\d+\.\d+-[0-9A-Za-z]+(?:[.-][0-9A-Za-z]+)*(?:\+[0-9A-Za-z.-]+)?$`)
	errUpdateSchedule = errors.New("native_update_schedule_unavailable")
	errUpdateLink     = errors.New("native_update_link_unavailable")
)

func nativeUpdateChannel(version, saved string) string {
	if slices.Contains(protocol.UpdateChannelSetting().Values, saved) {
		return saved
	}
	if preReleaseVersion.MatchString(version) {
		return "preview"
	}
	return "stable"
}

func (n *nativeMain) configureUpdater(saved string, automatic bool) {
	u := &n.updater
	channel := nativeUpdateChannel(buildinfo.Version, saved)
	u.automatic = automatic
	if channel != u.channel {
		n.stopUpdater()
		u.result, u.err, u.checked, u.notesOpen = nativeUpdateResult{}, nil, time.Time{}, false
		u.result.installTarget, u.result.installSupport = mygoUpdateTarget()
		u.channel = channel
		n.restoreUpdateCheck(channel)
	}
}

func (n *nativeMain) restoreUpdateCheck(channel string) {
	if n.window == nil || n.shell == nil {
		return
	}
	go func() {
		request := residentRequest{Operation: "update-check", UpdateChannel: channel}
		_ = n.shell.resident.send(context.Background(), request, 4*time.Second)
	}()
}

func (check *nativeUpdateCheck) validFor(channel, version string, now time.Time) bool {
	return check != nil && check.Result.Channel == channel && check.Result.CurrentVersion == version &&
		!check.Checked.After(now) && now.Sub(check.Checked) < nativeUpdateInterval
}

func (n *nativeMain) stopUpdater() {
	u := &n.updater
	u.generation++
	u.confirm = false
	u.checking = false
}

func (u *nativeUpdater) applyCheck(check *nativeUpdateCheck) bool {
	if check.Result.Channel != u.channel || !check.Checked.After(u.checked) {
		return false
	}
	result := check.Result
	if u.confirm {
		previous, candidate := u.result.Available, result.Available
		u.confirm = previous != nil && candidate != nil && previous.Version == candidate.Version &&
			previous.Artifact != nil && candidate.Artifact != nil && *previous.Artifact == *candidate.Artifact
	}
	result.installTarget, result.installSupport = u.result.installTarget, u.result.installSupport
	u.result, u.err, u.checked, u.notesOpen = result, nil, check.Checked, false
	if check.Failure != "" {
		u.err = errors.New(check.Failure)
	}
	return true
}

func (n *nativeMain) checkForUpdates() {
	u := &n.updater
	if u.channel == "" || u.checking || u.installing() {
		return
	}
	n.stopUpdater()
	u.checking, u.installErr = true, nil
	request := residentRequest{Operation: "update-check", UpdateChannel: u.channel, UpdateNow: true}
	generation := u.generation
	go func() {
		err := n.shell.resident.send(context.Background(), request, 5*time.Second)
		if err == nil {
			return
		}
		mygo.RunOnMain(func() {
			if n.window.IsDestroyed() || n.updater.generation != generation {
				return
			}
			u.checking, u.err = false, err
			if n.settingsPaneVisible("about") {
				n.window.Invalidate()
			}
		})
	}()
}

func (u *nativeUpdater) applyCheckEvent(reply residentReply) bool {
	if reply.UpdateChannel != u.channel || u.installing() {
		return false
	}
	changed := u.checking != reply.UpdateChecking
	u.checking = reply.UpdateChecking
	if reply.UpdateCheck != nil && u.applyCheck(reply.UpdateCheck) {
		switch u.result.installSupport {
		case updateDeb, updateRPM, "updater_support_package_tools_missing":
			u.result.installTarget, u.result.installSupport = mygoUpdateTarget()
		}
		changed = true
	}
	return changed
}

func (n *nativeMain) installUpdate() {
	u := &n.updater
	available := u.result.Available
	if u.checking || u.installing() || available == nil || available.Artifact == nil || u.result.installTarget == "" {
		return
	}
	u.startingInstall, u.installErr, u.err = true, nil, nil
	request := residentRequest{Operation: "install-update", UpdateChannel: u.channel, UpdateVersion: available.Version}
	go func() {
		err := n.shell.resident.send(context.Background(), request, 5*time.Second)
		n.window.Update(func() {
			if n.window.IsDestroyed() {
				return
			}
			u.startingInstall = false
			if err != nil && !u.installing() {
				u.installErr = err
			}
		})
	}()
}

func (u *nativeUpdater) applyInstallStatus(status residentUpdateStatus) bool {
	var previousFailure string
	if u.installErr != nil {
		previousFailure = u.installErr.Error()
	}
	changed := u.startingInstall || u.install != status.Progress || previousFailure != status.Failure
	u.startingInstall = false
	u.install = status.Progress
	if status.Failure == "" {
		u.installErr = nil
		return changed
	}
	if previousFailure != status.Failure {
		u.installErr = errors.New(status.Failure)
	}
	changed = changed || u.confirm
	u.confirm = false
	if candidate := u.result.Available; candidate != nil && candidate.Artifact != nil {
		available := *candidate
		available.Artifact = nil
		u.result.Available = &available
		changed = true
	}
	return changed
}

// Record external requests before they run so a restarted desktop preserves the interval.
func recordNativeUpdateAttempt(database, channel string, automatic bool, now time.Time) (bool, error) {
	if (channel != "stable" && channel != "preview") || !filepath.IsAbs(database) {
		return false, client.ErrProtocol
	}
	directory := filepath.Dir(database)
	path := filepath.Join(directory, "mygo-update-"+channel+".stamp")
	if automatic {
		info, err := os.Lstat(path)
		switch {
		case err == nil && !info.Mode().IsRegular():
			return false, errUpdateSchedule
		case err == nil && now.Sub(info.ModTime()) < nativeUpdateInterval:
			return false, nil
		case err != nil && !os.IsNotExist(err):
			return false, err
		}
	}
	file, err := os.CreateTemp(directory, ".mygo-update-")
	if err != nil {
		return false, err
	}
	defer os.Remove(file.Name())
	if err := file.Close(); err != nil {
		return false, err
	}
	if err := os.Chtimes(file.Name(), now, now); err != nil {
		return false, err
	}
	if err := os.Rename(file.Name(), path); err != nil {
		return false, err
	}
	return true, nil
}

func parseNativeUpdate(raw json.RawMessage, channel string) (nativeUpdateResult, error) {
	var result nativeUpdateResult
	if err := json.Unmarshal(raw, &result); err != nil || result.Channel != channel || result.CurrentVersion == "" {
		return nativeUpdateResult{}, client.ErrProtocol
	}
	switch result.Status {
	case "available":
		if result.Available != nil && result.Available.Version != "" && result.Available.ReleaseURL != "" {
			return result, nil
		}
	case "current", "ahead", "unpublished":
		if result.Available == nil {
			return result, nil
		}
	}
	return nativeUpdateResult{}, client.ErrProtocol
}

func (n *nativeMain) aboutSettings(c *ui.Context, kit uikit.Kit) {
	ui.Text(c, n.text("build_info")).FontWeight(600)
	kit.SettingsDisclosure(c, n.text("build_details"), &n.buildDetailsOpen, func() {
		ui.Column(c).Gap(6).FillWidth().Padding(6).Children(func() { n.aboutBuildDetails(c) })
	})
	n.updateSettings(c, kit)
}

func (n *nativeMain) aboutBuildDetails(c *ui.Context) {
	version := protocol.Version
	source := n.text("build_source_unknown")
	switch buildinfo.SourceState {
	case "verified_checkout":
		source = n.text("build_source_verified")
	case "modified_checkout":
		source = n.text("build_source_modified")
	}
	for _, pair := range [][2]string{
		{n.text("app_version"), buildinfo.Version},
		{n.text("build_identifier"), buildinfo.BuildID},
		{n.text("build_source_revision"), buildinfo.SourceRevision},
		{n.text("build_source_state"), source},
		{n.text("build_target"), buildinfo.Target},
		{n.text("build_protocol"), fmt.Sprintf("%d.%d", version.Major, version.Minor)},
		{"MyGo", buildinfo.MyGoVersion()},
	} {
		n.aboutValue(c, pair[0], pair[1])
	}
	profile := n.profile.View()
	switch {
	case profile.Schema != 0:
		n.aboutValue(c, n.text("build_database_schema"), strconv.FormatUint(uint64(profile.Schema), 10))
	case profile.ReadFailed:
		ui.Text(c, n.text("build_info_unavailable")).Wrap()
		if n.mainKit().Button(c, uikit.ButtonOptions{Label: n.text("build_info_retry"), Disabled: n.session == nil}).Clicked() {
			n.loadProfileSettings()
		}
	default:
		ui.Text(c, n.text("build_info_loading")).Wrap()
		n.loadProfileSettings()
	}
	if platform.NativeWayland() {
		ui.Column(c.Key("wayland-capabilities")).Gap(4).FillWidth().Children(func() {
			n.aboutWayland(c)
		})
	}
}

func (n *nativeMain) aboutWayland(c *ui.Context) {
	ui.Text(c, n.text("wayland_support_title")).FontWeight(600).Wrap()
	report := n.waylandPlatform
	if report == nil || report.Wayland == nil {
		message := n.text("platform_capabilities_checking")
		if n.waylandPlatformReady {
			message = n.text("platform_capabilities_unavailable")
		}
		ui.Text(c, message).Wrap()
		return
	}
	if connection := report.Wayland.Connection; connection != nil {
		n.aboutValue(c, n.text("wayland_clipboard_backend"), fmt.Sprintf("%s v%d", connection.Protocol, connection.BoundVersion))
	}
	access := n.text("wayland_unavailable")
	if report.Read.Available() && report.Write.Available() {
		access = n.text("wayland_data_control_access")
	} else if report.Wayland.Failure == "data_control_unavailable" {
		access = n.text("wayland_foreground_access")
	}
	n.aboutValue(c, n.text("wayland_read_write"), access)
	switch report.Read.Availability.Reason {
	case "extension_unavailable":
		ui.Text(c, n.text("wayland_data_control_missing")).Wrap()
	case "permission_denied":
		ui.Text(c, n.text("wayland_data_control_denied")).Wrap()
	case "disabled_by_configuration":
		ui.Text(c, n.text("wayland_data_control_disabled")).Wrap()
	}
	if report.ResolveSource.Availability.Reason == "protocol_limit" {
		n.aboutValue(c, n.text("wayland_source_identity"), n.text("wayland_source_unavailable"))
	}
	if report.AutoPaste.Availability.Reason == "adapter_unavailable" {
		ui.Text(c, n.text("wayland_remote_desktop_not_integrated")).Wrap()
	}
	if report.WindowInteractions.Screenshot.Available() || report.WindowInteractions.ScreenshotRequestable {
		ui.Text(c, n.text("wayland_portal_scope")).Wrap()
	}
}

func (n *nativeMain) aboutValue(c *ui.Context, label, value string) {
	ui.Text(c, label).FontWeight(600).Wrap()
	ui.Text(c, value).Wrap().Selectable()
}

func (n *nativeMain) updateSettings(c *ui.Context, kit uikit.Kit) {
	u := &n.updater
	busy := u.checking || u.installing()
	updateErr := u.err
	if u.installErr != nil {
		updateErr = u.installErr
	}
	disabled := u.channel == "" || busy || n.mutating || n.session == nil || n.history.State().ServiceInstanceId == ""
	title := n.text("updater_title")
	support := n.updaterSupportDescription(u.result.installSupport)
	if !busy && u.result.Status == "" && updateErr == nil {
		support += "\n" + n.text("updater_not_checked")
	}
	kit.SettingsFieldLabel(c.Key("updater-heading"), title, n.settingsHelpLabel(title), support)
	auto := n.displayedToggle(protocol.SettingUpdateAutoCheck, u.automatic)
	autoLabel := n.text(protocol.SettingUpdateAutoCheckLabel)
	if kit.SettingsToggleField(c.Key(protocol.SettingUpdateAutoCheck), &auto, autoLabel, n.settingsHelpLabel(autoLabel), n.text("updater_auto_hint"),
		disabled || n.preferenceBusy(protocol.SettingUpdateAutoCheck)) {
		n.saveSetting(protocol.SettingUpdateAutoCheck, strconv.FormatBool(auto))
	}
	channelLabel := n.text(protocol.SettingUpdateChannelLabel)
	displayedChannel := n.displayedSetting(protocol.SettingUpdateChannel, u.channel)
	channelHint := n.text("updater_stable_hint")
	if displayedChannel == "preview" {
		channelHint = n.text("updater_preview_hint")
	}
	kit.SettingsField(c.Key(protocol.SettingUpdateChannel), uikit.SettingsFieldOptions{}).Children(func() {
		kit.SettingsInlineLabel(c, channelLabel, n.settingsHelpLabel(channelLabel), channelHint)
		setting := protocol.UpdateChannelSetting()
		options := make([]uikit.SelectOption, 0, len(setting.Values))
		for _, channel := range setting.Values {
			options = append(options, uikit.SelectOption{Value: channel, Label: n.text(setting.OptionLabelKeys[channel])})
		}
		kit.SettingsChoices(c, channelLabel, displayedChannel, options, true, disabled || n.preferenceBusy(protocol.SettingUpdateChannel), func(channel string) {
			n.saveSetting(protocol.SettingUpdateChannel, channel)
		})
	})
	current := buildinfo.Version
	if u.result.CurrentVersion != "" {
		current = u.result.CurrentVersion
	}
	kit.UpdateVersionRow(c.Key("updater-current-version"), n.text("updater_current_version"), current)
	channelVersion := u.result.ChannelVersion
	if channelVersion == "" && u.result.Available != nil {
		channelVersion = u.result.Available.Version
	}
	if channelVersion != "" {
		ui.Column(c.Key("updater-channel-version")).FillWidth().Transition(nativeSettingReveal).Children(func() {
			kit.UpdateVersionRow(c, n.text("updater_channel_version"), channelVersion)
		})
	}
	check := n.text("updater_check_now")
	if u.checking {
		check = n.text("updater_checking")
	}
	kit.UpdateActions(c.Key("updater-actions"), func() {
		if kit.UpdateAction(c.Key("updater-check"), uikit.UpdateCheck, check, disabled).Clicked() {
			n.checkForUpdates()
		}
		label, target := n.text("updater_all_releases"), desktopReleasesURL
		if available := u.result.Available; available != nil {
			label, target = n.text("updater_open_release"), available.ReleaseURL
			if available.Artifact != nil && u.result.installTarget != "" {
				install := kit.UpdateAction(c.Key("updater-install"), uikit.UpdateInstall, n.text("updater_install"), disabled)
				install.Transition(nativeSettingReveal)
				if install.Clicked() {
					u.confirm = true
				}
			}
		}
		if kit.UpdateAction(c.Key("updater-releases"), uikit.UpdateReleases, label, false).Clicked() {
			if err := n.shell.OpenURL(target); err != nil {
				u.err = errUpdateLink
			} else if errors.Is(u.err, errUpdateLink) {
				u.err = nil
			}
		}
	})
	n.drawUpdateProgress(c, kit)
	status := ""
	switch u.result.Status {
	case "current":
		status = n.text("updater_current")
	case "ahead":
		status = n.text("updater_ahead")
	case "available":
		status = n.text("updater_found")
		switch u.result.installSupport {
		case "updater_support_package_tools_missing":
			status += "\n" + n.text("updater_support_package_tools_missing")
		case updateDeb, updateRPM:
			if u.result.Available != nil && u.result.Available.Artifact == nil {
				status += "\n" + n.text("updater_support_package_signature_missing")
			}
		}
	case "unpublished":
		status = n.text("updater_unpublished")
	}
	previewMissing := u.channel == "preview" && u.result.Status != "unpublished" && slices.Contains(u.result.UnpublishedChannels, "preview")
	if !busy && (status != "" || updateErr != nil) || !u.checked.IsZero() || previewMissing {
		details := nativeSettingReveal
		details.Height = true
		ui.Column(c.Key("updater-result")).FillWidth().Gap(4).Clip().Transition(details).Children(func() {
			if !busy && status != "" {
				ui.Text(c.Key("updater-status"), status).Wrap()
			}
			if !u.checked.IsZero() {
				ui.Text(c.Key("updater-checked"), n.text("updater_checked_at")+" "+u.checked.Format("15:04:05")).Wrap()
			}
			if !busy && updateErr != nil {
				ui.Text(c.Key("updater-error"), n.updateError(updateErr)).TextColor(c.Theme().Danger).Wrap()
			}
			if previewMissing {
				ui.Text(c.Key("updater-preview-missing"), n.text("updater_preview_index_missing")).Wrap()
			}
		})
	}
	if available := u.result.Available; available != nil {
		ui.Column(c.Key("updater-release-notes")).FillWidth().Transition(nativeSettingReveal).Children(func() {
			kit.SettingsDisclosure(c, n.text("updater_release_notes"), &u.notesOpen, func() {
				notes := available.Notes
				if notes == "" {
					notes = n.text("updater_no_notes")
				}
				ui.Text(c.Key("release-notes-body"), notes).Wrap().Selectable().Transition(nativeSettingReveal)
			})
		})
	}
}

func (n *nativeMain) updaterSupportDescription(reason string) string {
	switch reason {
	case "updater_support_nsis":
		return n.text("updater_support_nsis")
	case "updater_support_appimage":
		return n.text("updater_support_appimage")
	case updateDeb, updateRPM:
		return n.text("updater_support_system_install")
	case "updater_support_readonly":
		return n.text("updater_support_readonly")
	case "updater_support_package":
		return n.text("updater_support_package")
	case "updater_support_package_tools_missing":
		return n.text("updater_support_package_tools_missing")
	case "updater_support_portable":
		return n.text("updater_support_portable")
	default:
		return n.text("updater_support_unavailable")
	}
}

func (n *nativeMain) drawUpdateProgress(c *ui.Context, kit uikit.Kit) {
	progress := n.updater.install
	options := uikit.UpdateProgressOptions{Amount: "100%", Fraction: 1, Label: n.text("updater_download_progress")}
	switch progress.Phase {
	case updateDownloading:
		options.Status = n.text("updater_downloading")
		if progress.Total > 0 {
			options.Fraction = min(1, float64(progress.Downloaded)/float64(progress.Total))
			options.Amount = fmt.Sprintf("%d%%", min(100, progress.Downloaded*100/progress.Total))
		} else {
			options.Fraction = -1
			options.Amount = fmt.Sprintf("%.1f MiB", float64(progress.Downloaded)/(1024*1024))
		}
	case updateVerified, updateInstalling:
		options.Verified = n.text("updater_verified")
		options.Status = options.Verified
		if progress.Phase == updateInstalling {
			options.Status = n.text("updater_installing")
		}
	default:
		return
	}
	ui.Column(c.Key("updater-progress")).FillWidth().Transition(nativeSettingReveal).Children(func() {
		kit.UpdateProgress(c, options)
	})
}

func (n *nativeMain) drawBackgroundUpdate(c *ui.Context, kit uikit.Kit) {
	u := &n.updater
	if u.install.Phase == updateNotInstalling && u.installErr == nil {
		return
	}
	ui.Column(c.Key("background-update")).FillWidth().Padding(4, 8).Transition(nativeSettingReveal).Children(func() {
		n.drawUpdateProgress(c, kit)
		if u.installErr != nil {
			ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(6).Role(ui.RoleStatus).Children(func() {
				ui.Text(c, n.updateError(u.installErr)).Grow(1).Wrap().TextColor(c.Theme().Danger)
				if kit.Button(c, uikit.ButtonOptions{Label: n.text("common_close")}).Clicked() {
					u.installErr = nil
				}
			})
		}
	})
}

func (n *nativeMain) updateError(err error) string {
	switch err.Error() {
	case "update_download_or_signature_failed":
		return n.text("updater_error_download_verify")
	case "update_busy":
		return n.text("updater_error_busy")
	case "update_install_failed":
		return n.text("updater_error_install")
	case "update_installation_unsupported":
		return n.text("updater_support_unavailable")
	case errUpdateSchedule.Error():
		return n.text("updater_error_storage")
	case errUpdateLink.Error():
		return n.text("updater_error_link")
	case "update_check_failed":
		return n.text("updater_error_network")
	case "update_server_failed":
		return n.text("updater_error_server")
	case "update_invalid_manifest", "update_invalid_stable_manifest", "update_invalid_version", "update_invalid_endpoint":
		return n.text("updater_error_metadata")
	case "update_untrusted_download", "update_invalid_signature", "update_signature_version_mismatch":
		return n.text("updater_error_verification")
	default:
		return n.text("updater_error_unknown")
	}
}
