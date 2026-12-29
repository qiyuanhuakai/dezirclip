package main

import (
	"context"
	"github.com/MoeForge/moego/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"github.com/MoeForge/moego/regexp"
	"slices"
	"strconv"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/dezirclip/clients/go/client"
	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
	updates "github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/updater"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/internal/buildinfo"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/internal/desktop/application"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/internal/desktop/platform"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/controls"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/patterns"
)

type nativeInstallProgress = updates.Progress
type residentUpdateStatus = updates.InstallStatus
type nativeUpdateResult = updates.Result
type nativeUpdateCheck = updates.Check

const (
	nativeUpdateInterval = updates.CheckInterval
	updateNotInstalling  = updates.NotInstalling
	updateDownloading    = updates.Downloading
	updateVerified       = updates.Verified
	updateInstalling     = updates.Installing
)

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
	channel := nativeUpdateChannel(buildinfo.Version, saved)
	if n.updater.Configure(channel, automatic) {
		n.updateNotesOpen = false
		n.updater.SetSupport(mygoUpdateTarget())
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

func (n *nativeMain) checkForUpdates() {
	check, started := n.updater.BeginCheck()
	if !started {
		return
	}
	n.syncNativeView()
	request := residentRequest{Operation: "update-check", UpdateChannel: check.Channel, UpdateNow: true}
	go func() {
		err := n.shell.resident.send(context.Background(), request, 5*time.Second)
		if err == nil {
			return
		}
		mygo.RunOnMain(func() {
			if !n.window.IsDestroyed() && n.updater.CheckFailed(check, err) && n.settingsPaneVisible("about") {
				n.syncNativeView()
			}
		})
	}()
}

func (n *nativeMain) applyUpdateCheck(reply residentReply) bool {
	changed, completed := n.updater.ApplyCheck(reply.UpdateChannel, reply.UpdateChecking, reply.UpdateCheck)
	if completed {
		n.updateNotesOpen = false
		switch n.updater.View().Support {
		case updateDeb, updateRPM, "updater_support_package_tools_missing":
			n.updater.SetSupport(mygoUpdateTarget())
		}
	}
	return changed
}

func (n *nativeMain) installUpdate(candidate updates.Confirmation) {
	attempt, started := n.updater.BeginInstall(candidate)
	if !started {
		return
	}
	n.syncNativeView()
	request := residentRequest{
		Operation: "install-update", UpdateChannel: candidate.Channel, UpdateVersion: candidate.Version,
		UpdateArtifact: &candidate.Artifact,
	}
	go func() {
		err := n.shell.resident.send(context.Background(), request, 5*time.Second)
		n.window.Update(func() {
			if !n.window.IsDestroyed() {
				n.updater.FinishInstallRequest(attempt, err)
				n.syncNativeView()
			}
		})
	}()
}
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

func (n *nativeMain) aboutSettings(c *ui.Context) {
	ui.Text(n.text("build_info")).Style(s.FontWeight(600))
	buildOpen := ui.NewSignal(n.buildDetailsOpen)
	ui.Watch(buildOpen.Get, func(open, _ bool) { n.buildDetailsOpen = open })
	n.settingsForm().Disclosure(c, n.text("build_details"), buildOpen, func() {
		ui.Column().Style(s.Width(s.Fill), s.Gap(6), s.Padding(6)).Children(func() { n.aboutBuildDetails(c) })
	})
	n.updateSettings(c)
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
	type profileDisplay struct {
		schema           uint32
		failed, disabled bool
	}
	profile := nativeSettingsValue(n, func() profileDisplay {
		state := n.profile.View()
		return profileDisplay{state.Schema, state.ReadFailed, n.session == nil}
	})
	ui.DynamicOn(profile.Get, func(state profileDisplay) {
		switch {
		case state.schema != 0:
			n.aboutValue(c, n.text("build_database_schema"), strconv.FormatUint(uint64(state.schema), 10))
		case state.failed:
			ui.Text(n.text("build_info_unavailable")).Style(s.Wrap(true))
			n.mainInputs().Button(c, controls.CommandOptions{Label: n.text("build_info_retry"), Disabled: state.disabled}).
				OnClick(n.loadProfileSettings)
		default:
			ui.Text(n.text("build_info_loading")).Style(s.Wrap(true))
			n.loadProfileSettings()
		}
	})
	if platform.NativeWayland() {
		ui.Column().Key("wayland-capabilities").Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
			ready := nativeSettingsValue(n, func() bool { return n.waylandPlatformReady })
			report := nativeSettingsValue(n, func() *application.PlatformReport { return n.waylandPlatform })
			monitor := nativeSettingsValue(n, func() bool { return n.clipboardMonitoring })
			ui.Dynamic(func() {
				ready.Get()
				report.Get()
				monitor.Get()
				n.aboutWayland(c)
			})
		})
	}
}

func (n *nativeMain) aboutWayland(c *ui.Context) {
	ui.Text(n.text("wayland_support_title")).Style(s.FontWeight(600), s.Wrap(true))
	report := n.waylandPlatform
	if report == nil || report.Wayland == nil {
		message := n.text("platform_capabilities_checking")
		if n.waylandPlatformReady {
			message = n.text("platform_capabilities_unavailable")
		}
		ui.Text(message).Style(s.Wrap(true))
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
		if n.clipboardMonitoring && report.Wayland.Failure == "data_control_unavailable" {
			ui.Text(n.text("wayland_gnome_capture")).Style(s.Wrap(true))
		} else {
			ui.Text(n.text("wayland_data_control_missing")).Style(s.Wrap(true))
		}
	case "permission_denied":
		ui.Text(n.text("wayland_data_control_denied")).Style(s.Wrap(true))
	case "disabled_by_configuration":
		ui.Text(n.text("wayland_data_control_disabled")).Style(s.Wrap(true))
	}
	if report.ResolveSource.Availability.Reason == "protocol_limit" {
		n.aboutValue(c, n.text("wayland_source_identity"), n.text("wayland_source_unavailable"))
	}
	if report.AutoPaste.Availability.Reason == "adapter_unavailable" {
		ui.Text(n.text("wayland_remote_desktop_not_integrated")).Style(s.Wrap(true))
	}
	screenshot := n.waylandScreenshotPortalHint()
	if screenshot == "" {
		screenshot = n.text("wayland_portal_scope")
	}
	ui.Text(screenshot).Style(s.Wrap(true))
}

// This describes portal support. Settings also checks how the Host can deliver a screenshot.
func (n *nativeMain) waylandScreenshotPortalHint() string {
	screen := n.waylandPlatform.WindowInteractions
	if screen.Screenshot.Available() || screen.ScreenshotRequestable {
		return ""
	}
	switch screen.Screenshot.Availability.Reason {
	case "extension_unavailable":
		return n.text("wayland_screenshot_unavailable")
	case "adapter_unavailable":
		return n.text("wayland_screenshot_adapter_unavailable")
	default:
		return n.text("platform_capabilities_unavailable")
	}
}

func (n *nativeMain) aboutValue(_ *ui.Context, label, value string) {
	ui.Text(label).Style(s.FontWeight(600), s.Wrap(true))
	ui.Text(value).Style(s.Wrap(true)).Selectable()
}

type nativeUpdatePanel struct {
	installed, channelVersion    string
	support, status, failure     string
	checkedAt, releaseURL, notes string
	checking, disabled           bool
	canInstall, previewMissing   bool
	progress                     nativeInstallProgress
}

func (n *nativeMain) readUpdatePanel() nativeUpdatePanel {
	u := n.updater.View()
	busy := u.Checking || u.Installing()
	state := nativeUpdatePanel{
		checking: u.Checking, progress: u.Progress,
		disabled:  u.Channel == "" || busy || n.mutating || n.session == nil || n.history.State().ServiceInstanceId == "",
		installed: buildinfo.Version, channelVersion: u.Result.ChannelVersion,
		support: n.updaterSupportDescription(u.Support), canInstall: u.CanInstall(),
		previewMissing: u.Channel == "preview" && u.Result.Status != "unpublished" && slices.Contains(u.Result.UnpublishedChannels, "preview"),
	}
	if u.Result.CurrentVersion != "" {
		state.installed = u.Result.CurrentVersion
	}
	if available := u.Result.Available; available != nil {
		state.releaseURL, state.notes = available.ReleaseURL, available.Notes
		if state.channelVersion == "" {
			state.channelVersion = available.Version
		}
		if state.notes == "" {
			state.notes = n.text("updater_no_notes")
		}
	}
	if !u.Checked.IsZero() {
		state.checkedAt = n.text("updater_checked_at") + " " + u.Checked.Format("15:04:05")
	}
	if busy {
		return state
	}
	updateErr := u.CheckError
	if u.InstallError != nil {
		updateErr = u.InstallError
	}
	if updateErr != nil {
		state.failure = n.updateError(updateErr)
	} else if u.Result.Status == "" {
		state.support += "\n" + n.text("updater_not_checked")
	}
	switch u.Result.Status {
	case "current":
		state.status = n.text("updater_current")
	case "ahead":
		state.status = n.text("updater_ahead")
	case "available":
		state.status = n.text("updater_found")
		switch u.Support {
		case "updater_support_package_tools_missing":
			state.status += "\n" + n.text("updater_support_package_tools_missing")
		case updateDeb, updateRPM:
			if u.Result.Available != nil && u.Result.Available.Artifact == nil {
				state.status += "\n" + n.text("updater_support_package_signature_missing")
			}
		}
	case "unpublished":
		state.status = n.text("updater_unpublished")
	}
	return state
}

func updateVersionLabel(version string) string {
	if version == "" {
		return "—"
	}
	return "v" + version
}

func (n *nativeMain) updateSettings(c *ui.Context) {
	form := n.settingsForm()
	state := nativeSettingsValue(n, n.readUpdatePanel)
	title := n.text("updater_title")
	ui.DynamicOn(func() string { return state.Get().support }, func(support string) {
		n.settingsForm().FieldLabel(c, title, n.settingsHelpLabel(title), support)
	})
	auto := nativeSettingsValue(n, func() bool {
		return n.displayedToggle(protocol.SettingUpdateAutoCheck, n.updater.View().Automatic)
	})
	autoBusy := nativeSettingsValue(n, func() bool { return n.preferenceBusy(protocol.SettingUpdateAutoCheck) })
	autoLabel := n.text(protocol.SettingUpdateAutoCheckLabel)
	n.settingsForm().ToggleField(c, patterns.FormRowOptions{}, auto, autoLabel, n.settingsHelpLabel(autoLabel), n.text("updater_auto_hint"),
		func() bool { return state.Get().disabled || autoBusy.Get() }).
		OnChange(func() { n.saveSetting(protocol.SettingUpdateAutoCheck, strconv.FormatBool(auto.Peek())) })
	channelLabel := n.text(protocol.SettingUpdateChannelLabel)
	readChannel := func() string {
		return n.displayedSetting(protocol.SettingUpdateChannel, n.updater.View().Channel)
	}
	channel := nativeSettingsValue(n, readChannel)
	channelBusy := nativeSettingsValue(n, func() bool { return n.preferenceBusy(protocol.SettingUpdateChannel) })
	n.settingsForm().Row(c, patterns.FormRowOptions{}).Children(func() {
		n.labeledSettingsHelp(c, channelLabel, n.settingsHelpLabel(channelLabel), func() string {
			hint := n.text("updater_stable_hint")
			if channel.Get() == "preview" {
				hint = n.text("updater_preview_hint")
			}
			return hint
		})
		setting := protocol.UpdateChannelSetting()
		options := make([]controls.RadioOption, 0, len(setting.Values))
		for _, option := range setting.Values {
			options = append(options, controls.RadioOption{Value: option, Label: n.text(setting.OptionLabelKeys[option])})
		}
		disabled := func() bool { return state.Get().disabled || channelBusy.Get() }
		if recipe := n.portableOnlyKit(); recipe != nil {
			portableSettingChoices(c, *recipe, channel, channelLabel, options, disabled, func(selected string) {
				n.saveSetting(protocol.SettingUpdateChannel, selected)
				channel.Set(readChannel())
				channelBusy.Set(n.preferenceBusy(protocol.SettingUpdateChannel))
			})
		} else {
			n.settingsForm().Choices(c, channelLabel, channel.Get, options, true, disabled,
				func(selected string) { n.saveSetting(protocol.SettingUpdateChannel, selected) })
		}
	})
	ui.DynamicOn(func() string { return state.Get().installed }, func(version string) {
		form.ValuePair(c, n.text("updater_current_version"), updateVersionLabel(version))
	})
	ui.Show(func() bool { return state.Get().channelVersion != "" }, func() {
		ui.Column().Key("updater-channel-version").Style(s.Width(s.Fill), nativeSettingReveal).Children(func() {
			ui.DynamicOn(func() string { return state.Get().channelVersion }, func(version string) {
				form.ValuePair(c, n.text("updater_channel_version"), updateVersionLabel(version))
			})
		})
	})
	n.drawUpdateActions(c, form, state.Get)
	n.drawUpdateProgress(c, form, func() nativeInstallProgress { return state.Get().progress })
	n.drawUpdateResult(state.Get)
	notesOpen := nativeSettingsValue(n, func() bool { return n.updateNotesOpen })
	ui.Watch(notesOpen.Get, func(open, _ bool) { n.updateNotesOpen = open })
	ui.Show(func() bool { return state.Get().notes != "" }, func() {
		ui.Column().Key("updater-release-notes").Style(s.Width(s.Fill), nativeSettingReveal).Children(func() {
			n.settingsForm().Disclosure(c, n.text("updater_release_notes"), notesOpen, func() {
				ui.Text(func() string { return state.Get().notes }).Key("release-notes-body").
					Style(s.Wrap(true), nativeSettingReveal).Selectable()
			})
		})
	})
}

func (n *nativeMain) labeledSettingsHelp(c *ui.Context, label, helpLabel string, description func() string) {
	open := ui.NewSignal(false)
	ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Basis(108), s.NoShrink(true), s.MaxWidth(s.Percent(100)), s.Gap(4)).
		Children(func() {
			ui.Row().Style(s.GapX(6), s.GapY(4), s.Wrap(true), s.Align(s.Center)).Children(func() {
				n.settingsForm().Label(c, label).Style(s.MinWidth(0), s.Wrap(true))
				n.settingsForm().Help(c, helpLabel, open, "")
			})
			ui.Show(open, func() {
				ui.Text(description).Style(s.Width(s.Fill), s.Wrap(true), s.LineHeight(1.5), s.TextColor(s.Palette.TextMuted))
			})
		})
}

type nativeUpdateActionState struct {
	checking, disabled bool
}

func (n *nativeMain) drawUpdateActions(c *ui.Context, form *patterns.Form, state func() nativeUpdatePanel) {
	form.Commands(c, func() {
		ui.DynamicOn(func() nativeUpdateActionState {
			current := state()
			return nativeUpdateActionState{current.checking, current.disabled}
		}, func(current nativeUpdateActionState) {
			label := n.text("updater_check_now")
			if current.checking {
				label = n.text("updater_checking")
			}
			form.Command(c, controls.Glyph("RefreshCw"), label, current.disabled).OnClick(n.checkForUpdates)
		})
		ui.Show(func() bool { return state().canInstall }, func() {
			ui.DynamicOn(func() bool { return state().disabled }, func(disabled bool) {
				form.Command(c, controls.Glyph("Download"), n.text("updater_install"), disabled).
					Style(nativeSettingReveal).OnClick(func() {
					n.updater.RequestConfirmation()
					n.syncNativeView()
				})
			})
		})
		ui.DynamicOn(func() bool { return state().releaseURL != "" }, func(available bool) {
			label := n.text("updater_all_releases")
			if available {
				label = n.text("updater_open_release")
			}
			form.Command(c, controls.Glyph("ExternalLink"), label, false).OnClick(func() {
				target := state().releaseURL
				if target == "" {
					target = desktopReleasesURL
				}
				n.updater.SetLinkResult(n.shell.OpenURL(target), errUpdateLink)
				n.syncNativeView()
			})
		})
	})
}

func (n *nativeMain) drawUpdateResult(state func() nativeUpdatePanel) {
	ui.Show(func() bool {
		current := state()
		return current.status != "" || current.checkedAt != "" || current.failure != "" || current.previewMissing
	}, func() {
		ui.Column().Key("updater-result").Style(s.Width(s.Fill), s.Gap(4), s.Overflow(s.Clip), nativeSettingReveal).Children(func() {
			status := func() string { return state().status }
			ui.Show(func() bool { return status() != "" }, func() { ui.Text(status).Style(s.Wrap(true)) })
			checked := func() string { return state().checkedAt }
			ui.Show(func() bool { return checked() != "" }, func() { ui.Text(checked).Style(s.Wrap(true)) })
			failure := func() string { return state().failure }
			ui.Show(func() bool { return failure() != "" }, func() {
				ui.Text(failure).Style(s.Wrap(true), s.TextColor(s.Palette.Danger))
			})
			ui.Show(func() bool { return state().previewMissing }, func() {
				ui.Text(n.text("updater_preview_index_missing")).Style(s.Wrap(true))
			})
		})
	})
}

func (n *nativeMain) updaterSupportDescription(reason string) string {
	switch reason {
	case "updater_support_mac_location":
		return n.text("updater_support_mac_location")
	case "updater_support_dmg":
		return n.text("updater_support_dmg")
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

func (n *nativeMain) drawUpdateProgress(c *ui.Context, form *patterns.Form, current func() nativeInstallProgress) {
	ui.Show(func() bool { return current().Phase != updateNotInstalling }, func() {
		ui.Column().Key("updater-progress").Style(s.Width(s.Fill), nativeSettingReveal).Children(func() {
			ui.DynamicOn(current, func(progress nativeInstallProgress) { n.updateProgressMeter(c, form, progress) })
		})
	})
}

func (n *nativeMain) updateProgressMeter(c *ui.Context, form *patterns.Form, progress nativeInstallProgress) {
	options := patterns.ProgressOptions{Symbol: controls.Glyph("ShieldCheck"), Amount: "100%", Fraction: 1, Label: n.text("updater_download_progress")}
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
		options.Note = n.text("updater_verified")
		options.Status = options.Note
		if progress.Phase == updateInstalling {
			options.Status = n.text("updater_installing")
		}
	default:
		return
	}
	form.Progress(c, options)
}

type nativeBackgroundUpdate struct {
	progress nativeInstallProgress
	failure  string
	inAbout  bool
}

func (n *nativeMain) readBackgroundUpdate() nativeBackgroundUpdate {
	u := n.updater.View()
	current := nativeBackgroundUpdate{progress: u.Progress, inAbout: n.settingsPaneVisible("about")}
	if u.InstallError != nil {
		current.failure = n.updateError(u.InstallError)
	}
	return current
}

func (n *nativeMain) syncBackgroundUpdate() {
	if n.presentation != nil {
		n.presentation.backgroundUpdate.Set(n.readBackgroundUpdate())
	}
}

func (n *nativeMain) drawBackgroundUpdate(c *ui.Context, state func() nativeBackgroundUpdate) {
	ui.Show(func() bool {
		current := state()
		return !current.inAbout && (current.progress.Phase != updateNotInstalling || current.failure != "")
	}, func() {
		ui.Column().Key("background-update").Style(s.Width(s.Fill), s.Padding(4, 8), nativeSettingReveal).Children(func() {
			n.drawUpdateProgress(c, n.settingsForm(), func() nativeInstallProgress { return state().progress })
			message := func() string { return state().failure }
			ui.Show(func() bool { return message() != "" }, func() {
				ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(6)).Role(ui.RoleStatus).Children(func() {
					ui.Text(message).Style(s.Grow(1), s.Wrap(true), s.TextColor(s.Palette.Danger))
					n.mainInputs().Button(c, controls.CommandOptions{Label: n.text("common_close")}).OnClick(func() {
						n.updater.DismissInstallError()
						n.syncNativeView()
					})
				})
			})
		})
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
