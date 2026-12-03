package updater

import (
	"errors"
	"testing"
	"time"
)

func TestConsentMustBelongToTheCurrentPromptAndCandidate(t *testing.T) {
	var u Controller
	u.Configure("preview", false)
	u.SetSupport("installer", "supported")
	now := time.Now()
	check := Check{Checked: now, Result: Result{Channel: "preview", Status: "available",
		Available: &Available{Version: "2.0.0", Artifact: &Artifact{URL: "package", Signature: "original"}},
	}}
	u.ApplyCheck("preview", false, &check)
	u.RequestConfirmation()
	first, ok := u.Confirmation()
	if !ok {
		t.Fatal("fixture did not open confirmation")
	}
	u.CancelConfirmation()
	u.RequestConfirmation()
	if _, started := u.BeginInstall(first); started {
		t.Fatal("closed confirmation dispatched an install")
	}
	current, ok := u.Confirmation()
	if !ok {
		t.Fatal("fixture did not reopen confirmation")
	}
	id, started := u.BeginInstall(current)
	if !started || !u.View().StartingInstall {
		t.Fatal("current confirmation did not dispatch")
	}
	u.ApplyInstallStatus(InstallStatus{Progress: Progress{Phase: Downloading, Downloaded: 2, Total: 4}})
	u.FinishInstallRequest(id, errors.New("late response"))
	if view := u.View(); view.InstallError != nil || view.Progress.Downloaded != 2 || !view.Installing() {
		t.Fatalf("late request response overrode resident progress: %+v", view)
	}
}
