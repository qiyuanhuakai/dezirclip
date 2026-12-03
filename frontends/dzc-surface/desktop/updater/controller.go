// Package updater owns update presentation state and consent without a window or installer.
package updater

import (
	"errors"
	"time"
)

const CheckInterval = 24 * time.Hour

type Artifact struct {
	URL, Signature string
}

type Available struct {
	Version, Notes, ReleaseURL string
	Artifact                   *Artifact
}

type Result struct {
	Channel, CurrentVersion, ChannelVersion, Status string
	Available                                       *Available
	UnpublishedChannels                             []string
}

type Check struct {
	Result  Result
	Checked time.Time
	Failure string
}

func (check *Check) ValidFor(channel, version string, now time.Time) bool {
	return check != nil && check.Result.Channel == channel && check.Result.CurrentVersion == version &&
		!check.Checked.After(now) && now.Sub(check.Checked) < CheckInterval
}

type Phase uint8

const (
	NotInstalling Phase = iota
	Downloading
	Verified
	Installing
)

type Progress struct {
	Phase             Phase
	Downloaded, Total int64
}

type InstallStatus struct {
	Progress Progress
	Failure  string
}

type Candidate struct {
	Channel, Version string
	Artifact         Artifact
}

type Confirmation struct {
	Candidate
	id uint64
}

type View struct {
	Channel                  string
	Automatic, Checking      bool
	Result                   Result
	CheckError, InstallError error
	Checked                  time.Time
	Progress                 Progress
	InstallTarget, Support   string
	StartingInstall          bool
}

func (v View) Installing() bool { return v.StartingInstall || v.Progress.Phase != NotInstalling }

func (v View) CanInstall() bool {
	return v.Result.Available != nil && v.Result.Available.Artifact != nil && v.InstallTarget != ""
}

type CheckRequest struct {
	Channel string
	ID      uint64
}

// Controller is owned by a single presentation thread. The consumer performs
// the resulting effects and applies updates from the resident on that thread.
type Controller struct {
	view         View
	confirmation Confirmation
	selectionID  uint64
	checkID      uint64
	installID    uint64
}

func (u *Controller) View() View { return u.view }

func (u *Controller) Configure(channel string, automatic bool) bool {
	u.view.Automatic = automatic
	if channel == u.view.Channel {
		return false
	}
	u.Stop()
	u.view.Channel = channel
	u.view.Result, u.view.CheckError, u.view.Checked = Result{}, nil, time.Time{}
	return true
}

func (u *Controller) SetSupport(target, support string) {
	u.view.InstallTarget, u.view.Support = target, support
	if target == "" {
		u.CancelConfirmation()
	}
}

func (u *Controller) Stop() {
	u.checkID++
	u.CancelConfirmation()
	u.view.Checking = false
}

func (u *Controller) BeginCheck() (CheckRequest, bool) {
	if u.view.Channel == "" || u.view.Checking || u.view.Installing() {
		return CheckRequest{}, false
	}
	u.Stop()
	u.view.Checking, u.view.InstallError = true, nil
	return CheckRequest{Channel: u.view.Channel, ID: u.checkID}, true
}

func (u *Controller) CheckFailed(request CheckRequest, err error) bool {
	if request.ID != u.checkID || request.Channel != u.view.Channel || !u.view.Checking {
		return false
	}
	u.view.Checking, u.view.CheckError = false, err
	return true
}

// ApplyCheck accepts presentation updates from the resident. The second result
// reports a newly accepted completed check, separately from its busy indicator.
func (u *Controller) ApplyCheck(channel string, checking bool, check *Check) (changed, completed bool) {
	if channel != u.view.Channel || u.view.Installing() {
		return false, false
	}
	changed = u.view.Checking != checking
	u.view.Checking = checking
	if check == nil || check.Result.Channel != channel || !check.Checked.After(u.view.Checked) {
		return changed, false
	}
	u.view.Result, u.view.CheckError, u.view.Checked = check.Result, nil, check.Checked
	if check.Failure != "" {
		u.view.CheckError = errors.New(check.Failure)
	}
	if u.confirmation.Candidate != u.candidate() {
		u.CancelConfirmation()
	}
	return true, true
}

func (u *Controller) candidate() Candidate {
	if !u.view.CanInstall() || u.view.Result.Status != "available" {
		return Candidate{}
	}
	available := u.view.Result.Available
	return Candidate{Channel: u.view.Channel, Version: available.Version, Artifact: *available.Artifact}
}

func (u *Controller) RequestConfirmation() {
	if u.view.Checking || u.view.Installing() || u.confirmation.id != 0 {
		return
	}
	if candidate := u.candidate(); candidate != (Candidate{}) {
		u.selectionID++
		u.confirmation = Confirmation{Candidate: candidate, id: u.selectionID}
	}
}

func (u *Controller) Confirmation() (Confirmation, bool) {
	return u.confirmation, u.confirmation.id != 0
}

func (u *Controller) CancelConfirmation() { u.confirmation = Confirmation{} }

func (u *Controller) BeginInstall(confirmation Confirmation) (uint64, bool) {
	if confirmation.id == 0 || confirmation != u.confirmation || confirmation.Candidate != u.candidate() ||
		u.view.Checking || u.view.Installing() {
		return 0, false
	}
	u.CancelConfirmation()
	u.installID++
	u.view.StartingInstall, u.view.InstallError, u.view.CheckError = true, nil, nil
	return u.installID, true
}

func (u *Controller) FinishInstallRequest(id uint64, err error) {
	if id != u.installID || !u.view.StartingInstall {
		return
	}
	u.view.StartingInstall, u.view.InstallError = false, err
}

func (u *Controller) ApplyInstallStatus(status InstallStatus) bool {
	var previousFailure string
	if u.view.InstallError != nil {
		previousFailure = u.view.InstallError.Error()
	}
	changed := u.view.StartingInstall || u.view.Progress != status.Progress || previousFailure != status.Failure
	u.view.StartingInstall, u.view.Progress = false, status.Progress
	if status.Failure == "" {
		u.view.InstallError = nil
		return changed
	}
	if previousFailure != status.Failure {
		u.view.InstallError = errors.New(status.Failure)
	}
	_, confirming := u.Confirmation()
	u.CancelConfirmation()
	if candidate := u.view.Result.Available; candidate != nil && candidate.Artifact != nil {
		available := *candidate
		available.Artifact = nil
		u.view.Result.Available = &available
		changed = true
	}
	return changed || confirming
}

func (u *Controller) DismissInstallError() { u.view.InstallError = nil }

func (u *Controller) SetLinkResult(err, linkError error) {
	if err != nil {
		u.view.CheckError = linkError
	} else if errors.Is(u.view.CheckError, linkError) {
		u.view.CheckError = nil
	}
}
