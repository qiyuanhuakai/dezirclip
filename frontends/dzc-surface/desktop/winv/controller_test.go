package winv

import "testing"

func TestConfirmationBelongsToOriginalHostAndIsConsumedOnce(t *testing.T) {
	original := Scope{ServiceInstanceId: "original", ExpectedEpoch: 3}
	replacement := Scope{ServiceInstanceId: "replacement", ExpectedEpoch: 3}
	var controller Controller
	status := controller.BeginStatus(original)
	if status == nil || !controller.FinishStatus(status, original, false, nil) {
		t.Fatal("could not establish the original status")
	}
	match := func(binding string) bool { return binding == Binding || binding == "Win+V" }
	controller.RequestChange(original, true, "Ctrl+Shift+C", false, match)
	if !controller.View(original).Confirming {
		t.Fatal("change request did not open confirmation")
	}
	if controller.BeginChange(replacement) != nil || controller.View(replacement).Confirming {
		t.Fatal("stale confirmation was applied to a replacement Host")
	}
	status = controller.BeginStatus(replacement)
	if status == nil || !controller.FinishStatus(status, replacement, false, nil) {
		t.Fatal("could not establish the replacement status")
	}
	controller.RequestChange(replacement, true, "Ctrl+Shift+C", false, match)
	change := controller.BeginChange(replacement)
	if change == nil || change.Scope() != replacement || change.newKeys != "Ctrl+Shift+C\nSuper+V" {
		t.Fatal("change did not preserve the approved shortcut list and Host")
	}
	if controller.BeginChange(replacement) != nil || controller.BeginStatus(replacement) != nil {
		t.Fatal("a second operation started while the registry change was active")
	}
	if controller.FinishChange(change, original) || controller.View(original).Changing {
		t.Fatal("late change was applied to the unrelated Host")
	}
}
