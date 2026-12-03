package history

import (
	"testing"

	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
)

func TestClearConfirmationDoesNotTransferToAnotherHost(t *testing.T) {
	var h Controller
	h.Reset(protocol.RuntimeState{ServiceInstanceId: "first", PrivacyEpoch: 13}, Filter{})
	if !h.RequestClear() {
		t.Fatal("history scope did not allow its own confirmation")
	}
	old := h.ClearConfirmation()
	h.Reset(protocol.RuntimeState{ServiceInstanceId: "second", PrivacyEpoch: 13}, Filter{})
	if !h.RequestClear() {
		t.Fatal("replacement history scope did not allow a new confirmation")
	}
	next := h.ClearConfirmation()
	if _, ok := h.ConfirmClear(old); ok {
		t.Fatal("old dialog accepted a destructive operation on another Host")
	}
	h.CancelClear(old)
	authority, ok := h.ConfirmClear(next)
	if !ok || authority.ServiceInstanceId != "second" || authority.ExpectedEpoch != 13 {
		t.Fatalf("current dialog lost its authority: %+v", authority)
	}
	if _, ok := h.ConfirmClear(next); ok {
		t.Fatal("the consumed confirmation allowed a repeat operation")
	}
}
