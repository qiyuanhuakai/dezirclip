package preferences

import "testing"

func TestWriteAndReadResultsCannotCrossHosts(t *testing.T) {
	var c Controller
	first := Scope{Host: "original", Epoch: 7}
	second := Scope{Host: "replacement", Epoch: 7}
	c.Invalidate()
	read := c.BeginRead(first, false)
	write := c.BeginWrite(first, "app.sound_enabled", "true")
	if c.FinishWrite(write, second) || c.HasWrites() {
		t.Fatal("previous Host's write should retire without applying")
	}
	if c.FinishRead(read, second, false, true) != RetryRead {
		t.Fatal("previous Host's read must be replaced")
	}
	read = c.BeginRead(second, false)
	if read == nil || c.FinishRead(read, second, false, true) != ApplyRead {
		t.Fatal("replacement Host's snapshot should apply")
	}
}

func TestSnapshotReadWaitsForPendingWrites(t *testing.T) {
	var c Controller
	scope := Scope{Host: "host", Epoch: 3}
	const key = "app.quick_paste_enabled"
	saved := map[string]string{key: "false"}
	c.Invalidate()
	read := c.BeginRead(scope, false)
	write := c.BeginWrite(scope, key, "true")
	if write == nil || c.BeginWrite(scope, key, "false") != nil ||
		c.Displayed(saved, key, "") != "true" || saved[key] != "false" {
		t.Fatal("first write should be optimistic and block another write for that key")
	}
	if c.FinishRead(read, scope, false, true) != RetryRead || c.BeginRead(scope, false) != nil {
		t.Fatal("old snapshot should be rejected and fresh snapshot should wait for the write")
	}
	if !c.FinishWrite(write, scope) {
		t.Fatal("current write should apply")
	}
	next := c.Saved(saved, key, "true")
	if next[key] != "true" || saved[key] != "false" || c.BeginRead(scope, false) == nil {
		t.Fatal("acknowledgement should preserve the old snapshot and unblock reconciliation")
	}
}

func TestRenewingPresentationKeepsDisplayWithoutAcceptingOldWrite(t *testing.T) {
	var c Controller
	scope := Scope{Host: "host", Epoch: 3}
	const key = "app.privacy_protection"
	write := c.BeginWrite(scope, key, "false")
	c.Retire(true)
	if c.FinishWrite(write, scope) || c.Displayed(nil, key, "true") != "false" {
		t.Fatal("retiring the presentation should keep its optimistic display and reject its old receipt")
	}
	c.Retire(false)
	if c.HasWrites() || c.Displayed(nil, key, "true") != "true" {
		t.Fatal("the new presentation should display its newly loaded settings")
	}
}

func TestResetConfirmationAndReceiptBelongToTheirPresentation(t *testing.T) {
	var c Controller
	original := Scope{Host: "first", Epoch: 2}
	current := Scope{Host: "second", Epoch: 2}
	c.RequestReset(original)
	old := c.ResetConfirmation()
	if old == nil || c.ConfirmReset(old, current, false) {
		t.Fatal("a replacement Host cannot accept the old confirmation")
	}
	c.RequestReset(current)
	reset := c.ResetConfirmation()
	c.CancelReset(old)
	if reset == nil || !c.ConfirmReset(reset, current, false) {
		t.Fatal("a late cancel should leave the current confirmation available")
	}
	c.RequestReset(current)
	if c.ResetConfirmation() != nil {
		t.Fatal("a second reset confirmation opened before the first completed")
	}
	c.ResetApplied()
	if c.ResetFailed(reset, current) {
		t.Fatal("a failure reported after the reset event should not change the live result")
	}
}
