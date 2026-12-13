package main

import (
	"errors"
	"time"

	"github.com/egoist/mygo"
	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/internal/buildinfo"
)

// The macOS tray and history share an event thread. Keep the same scheduling,
// candidate validation and download policy used by the separate resident.
func (d *darwinDesktop) scheduleUpdate(delay time.Duration) {
	d.updateTimer = time.AfterFunc(delay, func() {
		mygo.RunOnMain(func() {
			if d.ctx.Err() != nil || d.window.IsDestroyed() {
				return
			}
			if d.settings[protocol.SettingUpdateAutoCheck] == "true" {
				channel := nativeUpdateChannel(buildinfo.Version, d.settings[protocol.SettingUpdateChannel])
				_ = d.checkUpdate(channel, true, true)
			}
			d.scheduleUpdate(time.Hour)
		})
	})
}

func (d *darwinDesktop) showCheck(channel string) {
	reply := residentReply{UpdateChannel: channel, UpdateChecking: d.checking[channel], UpdateCheck: d.updateChecks[channel]}
	if d.applyUpdateCheck(reply) && d.settingsPaneVisible("about") {
		d.syncNativeView()
		d.window.Invalidate()
	}
}

func (d *darwinDesktop) checkUpdate(channel string, now, automatic bool) error {
	if channel != "preview" && channel != "stable" {
		return errors.New("update_invalid_endpoint")
	}
	if d.installing {
		return errors.New("update_busy")
	}
	if now && !d.checking[channel] {
		database, err := d.library.owner.DesktopDatabase()
		if err != nil {
			return errUpdateSchedule
		}
		d.checking[channel] = true
		go func() {
			check, err := checkResidentUpdate(d.ctx, database, channel, automatic)
			mygo.RunOnMain(func() {
				if d.ctx.Err() != nil || d.window.IsDestroyed() {
					return
				}
				delete(d.checking, channel)
				if err != nil {
					check = failedResidentUpdateCheck(channel, buildinfo.Version, err, time.Now())
				}
				if check != nil {
					d.updateChecks[channel] = check
				}
				d.showCheck(channel)
			})
		}()
	}
	d.showCheck(channel)
	return nil
}

func (d *darwinDesktop) publishInstall(status residentUpdateStatus) {
	if d.updater.ApplyInstallStatus(status) {
		d.syncNativeView()
		d.window.Invalidate()
	}
}

func (d *darwinDesktop) startUpdate(r residentRequest) error {
	if d.installing || d.pasting.Load() || d.capturing.Load() || d.checking[r.UpdateChannel] ||
		r.UpdateChannel != d.updater.View().Channel {
		return errors.New("update_busy")
	}
	target, support := mygoUpdateTarget()
	if target == "" {
		return errors.New("update_installation_unsupported")
	}
	artifact, err := residentUpdateArtifact(d.updateChecks[r.UpdateChannel], r.UpdateChannel, r.UpdateVersion, r.UpdateArtifact)
	if err != nil {
		return err
	}
	d.installing = true
	progress := func(p nativeInstallProgress) {
		mygo.RunOnMain(func() {
			if d.ctx.Err() == nil && !d.window.IsDestroyed() && d.installing {
				d.publishInstall(residentUpdateStatus{Progress: p})
			}
		})
	}
	d.publishInstall(residentUpdateStatus{Progress: nativeInstallProgress{Phase: updateDownloading, Total: -1}})
	go func() {
		install, err := downloadResidentUpdate(d.ctx, artifact, r.UpdateVersion, target, support, progress)
		var handoff *mygoUpdateHandoff
		if err == nil {
			progress(nativeInstallProgress{Phase: updateVerified})
			handoff, err = prepareMyGoUpdate(install)
			discardResidentUpdate(install.Path)
		}
		mygo.RunOnMain(func() {
			if d.ctx.Err() != nil || d.window.IsDestroyed() {
				if handoff != nil {
					handoff.abort()
				}
				return
			}
			if err != nil || d.updater.View().Channel != r.UpdateChannel {
				if handoff != nil {
					handoff.abort()
				}
				d.installing = false
				failure := errUpdateInstall
				if errors.Is(err, errUpdateVerification) {
					failure = errUpdateVerification
				}
				d.publishInstall(residentUpdateStatus{Failure: failure.Error()})
				return
			}
			d.pendingUpdate = handoff
			d.publishInstall(residentUpdateStatus{Progress: nativeInstallProgress{Phase: updateInstalling}})
			mygo.App.Quit()
		})
	}()
	return nil
}
