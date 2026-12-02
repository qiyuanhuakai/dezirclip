package privacysession

import (
	"errors"
	"testing"

	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
)

func TestSessionChangeDoesNotReleaseReplacementPresentation(t *testing.T) {
	var controller Controller
	original := protocol.RuntimeState{ServiceInstanceId: "original", PrivacyEpoch: 2}
	next := protocol.RuntimeState{ServiceInstanceId: "next", PrivacyEpoch: 2}
	old := controller.Begin(original, true)
	if old == nil || controller.Begin(original, false) != nil {
		t.Fatal("a change must own the original presentation")
	}
	if params := old.Params(); params.ServiceInstanceId != original.ServiceInstanceId || params.ExpectedEpoch != original.PrivacyEpoch || !params.Active {
		t.Fatalf("unexpected request: %+v", params)
	}
	controller.Retire()
	current := controller.Begin(next, false)
	if accepted, _ := controller.Finish(old, next, protocol.DesktopRuntimeValue{}, errors.New("retired")); accepted ||
		current == nil || controller.Begin(next, true) != nil {
		t.Fatal("an old completion retired the replacement request")
	}
	receipt := protocol.DesktopRuntimeValue{State: next, Privacy: protocol.PrivacyState{PrivacyEpoch: next.PrivacyEpoch}}
	if accepted, err := controller.Finish(current, next, receipt, nil); !accepted || err != nil {
		t.Fatalf("the replacement could not finish: %v", err)
	}
}
