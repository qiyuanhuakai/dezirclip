package screencapture

import (
	"errors"
	"testing"

	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
)

func TestSelectionRejectsFrameAndDeliveryFromCanceledAttempt(t *testing.T) {
	var selections Selections
	old := selections.Begin(false, false)
	if old == nil || selections.Submit(old) || selections.Begin(true, false) != nil {
		t.Fatal("pending frame accepted a submission or a competing capture")
	}
	selections.Cancel()
	current := selections.Begin(false, true)
	if current == nil || selections.Present(old) {
		t.Fatal("a canceled frame was accepted by a replacement selection")
	}
	if !selections.Present(current) || selections.Present(current) || !selections.Submit(current) || selections.Submit(current) {
		t.Fatal("presentation or submission was not a single transition")
	}
	if accepted, _ := selections.Finish(old, true, Authority{}); accepted || !selections.Current(current) {
		t.Fatal("a canceled delivery affected the replacement capture")
	}
	if accepted, _ := selections.Finish(current, true, Authority{}); !accepted || selections.Current(current) {
		t.Fatal("the current selection did not finish")
	}
}

func TestRegionShortcutQueuesOnceUnderTheCompletedCaptureAuthority(t *testing.T) {
	var selections Selections
	authority := Authority{Instance: "profile-a", Epoch: 7}
	full := selections.Begin(true, false)
	if full == nil || selections.Present(full) {
		t.Fatal("full capture was presented as a region")
	}
	if selections.Begin(false, false) != nil {
		t.Fatal("competing settings action bypassed the current capture")
	}
	if accepted, next := selections.Finish(full, true, authority); !accepted || next != nil {
		t.Fatal("a rejected settings action should not queue a region")
	}
	full = selections.Begin(true, true)
	if selections.Begin(false, true) != nil || selections.Begin(false, true) != nil {
		t.Fatal("region shortcut started another capture before full-screen delivery")
	}
	if accepted, next := selections.Finish(full, true, authority); !accepted || next == nil || *next != authority {
		t.Fatal("queued region did not keep the delivered frame's authority")
	}
	if accepted, next := selections.Finish(full, true, authority); accepted || next != nil {
		t.Fatal("a duplicate full-screen receipt scheduled another region")
	}
	full = selections.Begin(true, true)
	selections.Begin(false, true)
	if accepted, next := selections.Finish(full, false, authority); !accepted || next != nil {
		t.Fatal("a failed full-screen delivery restarted capture")
	}
}

func TestCaptureCapabilitiesRequireAcquisitionAndDelivery(t *testing.T) {
	begin, finish, save, crop := string(protocol.MethodDesktopScreenBegin), string(protocol.MethodDesktopScreenFinish),
		string(protocol.MethodDesktopScreenSave), string(protocol.MethodDesktopScreenCrop)
	tests := []struct {
		methods []string
		want    Capabilities
	}{
		{[]string{begin, crop}, Capabilities{}},
		{[]string{finish, crop}, Capabilities{}},
		{[]string{begin, save}, Capabilities{Available: true, SaveToHistory: true}},
		{[]string{begin, save, crop}, Capabilities{Available: true, SaveToHistory: true, Region: true}},
		{[]string{begin, save, finish, crop}, Capabilities{Available: true, Region: true}},
	}
	for _, c := range tests {
		if got := FromMethods(c.methods); got != c.want {
			t.Errorf("methods %v: got %+v, want %+v", c.methods, got, c.want)
		}
	}
}

func TestSettingsCaptureIgnoresRetiredOrForeignReceipts(t *testing.T) {
	var settings SettingsCapture
	original := Authority{Instance: "profile-a", Epoch: 7}
	replacement := Authority{Instance: "profile-b", Epoch: 7}
	if settings.Begin(true, Authority{}) != nil {
		t.Fatal("capture accepted a missing Host identity")
	}
	old := settings.Begin(true, original)
	if old == nil || !settings.Busy() || settings.Begin(false, original) != nil {
		t.Fatal("settings did not reserve its active capture")
	}
	settings.Retire()
	request := settings.Begin(false, replacement)
	if result := settings.Complete(old, replacement, errors.New("late failure")); result != Ignored || !settings.Busy() || settings.Failed() {
		t.Fatal("a retired receipt affected the replacement action")
	}
	if result := settings.Complete(request, original, nil); result != Ignored || settings.Busy() {
		t.Fatal("an authority mismatch was shown as a success")
	}
	request = settings.Begin(false, replacement)
	if result := settings.Complete(request, replacement, errors.New("unavailable")); result != CaptureFailed || !settings.Failed() {
		t.Fatal("a current failure did not reach the view")
	}
	request = settings.Begin(false, replacement)
	if result := settings.Complete(request, replacement, nil); result != RegionPresented || settings.Failed() || settings.Busy() {
		t.Fatal("an explicit region action did not clear the previous failure")
	}
}
