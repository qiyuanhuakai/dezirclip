package clipboardimport

import (
	"errors"
	"testing"

	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
)

func TestClipboardImportRechecksAuthorizationAndRequest(t *testing.T) {
	var c Controller
	state := protocol.RuntimeState{ServiceInstanceId: "host", PrivacyEpoch: 7}
	request := c.Begin(state, true)
	if !c.Current(request, state, true) || c.Begin(state, true) != nil {
		t.Fatal("one request should exclusively own the foreground read")
	}
	other := state
	other.ServiceInstanceId = "replacement"
	if c.Current(request, other, true) || c.Finish(request, other, true, true, nil) != Ignored || c.Pending() {
		t.Fatal("an equal epoch on a different Host cannot authorize the clipboard read or receive its result")
	}
	old := c.Begin(other, true)
	c.Retire()
	current := c.Begin(other, true)
	if c.Finish(old, other, true, true, nil) != Ignored || !c.Current(current, other, true) {
		t.Fatal("the retired request should not settle a replacement")
	}
	if c.Finish(current, other, true, false, errors.New("SensitiveAccessDenied")) != Protected || c.Pending() {
		t.Fatal("the current request should report denied access and release its pending state")
	}
}
