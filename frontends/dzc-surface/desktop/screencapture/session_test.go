package screencapture

import (
	"testing"

	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
)

func TestCaptureAuthorityRejectsReplacementHostAtSameEpoch(t *testing.T) {
	original := Authority{Instance: "original profile", Epoch: 7}
	state := protocol.RuntimeState{ServiceInstanceId: "replacement profile", PrivacyEpoch: 7}
	if err := original.check(state); err == nil || err.Error() != "ClipboardHostInstanceChanged" {
		t.Fatalf("replacement Host accepted: %v", err)
	}
	state.ServiceInstanceId = original.Instance
	state.PrivacyEpoch++
	if err := original.check(state); err == nil || err.Error() != "PrivacyEpochChanged" {
		t.Fatalf("stale privacy authorization accepted: %v", err)
	}
	state.PrivacyEpoch = original.Epoch
	if err := original.check(state); err != nil {
		t.Fatalf("original authority rejected: %v", err)
	}
}
