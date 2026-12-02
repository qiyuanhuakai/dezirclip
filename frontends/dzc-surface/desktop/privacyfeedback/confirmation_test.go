package privacyfeedback

import (
	"testing"

	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
)

func TestPrivacyFeedbackBindsOriginalDecisionAndAuthority(t *testing.T) {
	const id = int64(13)
	original := protocol.RuntimeState{ServiceInstanceId: "original", PrivacyEpoch: 5}
	replacement := protocol.RuntimeState{ServiceInstanceId: "replacement", PrivacyEpoch: 5}
	confirmation := New(original, id, "protect_source")
	if request := confirmation.DecisionRequest(); request.Id == nil || *request.Id != id ||
		request.ServiceInstanceId != original.ServiceInstanceId || request.ExpectedEpoch != original.PrivacyEpoch {
		t.Fatalf("decision lost its original scope: %+v", request)
	}
	token := "original decision"
	report := protocol.DesktopPolicyDecision{FeedbackToken: &token}
	if confirmation.FinishDecision(replacement, report, nil) || !confirmation.FinishDecision(original, report, nil) {
		t.Fatal("decision did not stay bound to its Host")
	}
	if _, ok := confirmation.Confirm(replacement); ok {
		t.Fatal("confirmation was reused for another Host")
	}
	if params, ok := confirmation.Confirm(original); !ok || params.FeedbackToken == nil || *params.FeedbackToken != token ||
		params.Action == nil || *params.Action != "protect_source" {
		t.Fatalf("confirmation lost the decision or action: %+v", params)
	}
	if _, ok := confirmation.Confirm(original); ok {
		t.Fatal("confirmation was submitted twice")
	}
	if !confirmation.AffectedBy(protocol.Event{Event: protocol.EventKindHistoryReset}) {
		t.Fatal("a history reset without an entry ID must retire the modal")
	}
}
