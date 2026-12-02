package privacyrules

import (
	"errors"
	"testing"

	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
)

func TestRuleRemovalBindsOriginalHostEpochAndView(t *testing.T) {
	original := Scope{Instance: "original", Epoch: 3}
	otherHost := Scope{Instance: "other", Epoch: 3}
	nextEpoch := Scope{Instance: "original", Epoch: 4}
	const id = "rule1"
	var rules Controller
	read, ok := rules.BeginRead(original)
	if !ok || !rules.FinishRead(read, original, []protocol.PolicyRuleValue{{Id: id}}, nil) || !rules.Confirm(original, id) {
		t.Fatal("could not confirm the original rule")
	}
	for _, scope := range []Scope{otherHost, nextEpoch} {
		if _, ok := rules.BeginRemoval(scope, id); ok {
			t.Fatalf("stale confirmation was accepted for %+v", scope)
		}
	}
	request, ok := rules.BeginRemoval(original, id)
	params := request.Params()
	if !ok || params.ServiceInstanceId != original.Instance || params.ExpectedEpoch != original.Epoch ||
		params.RuleId == nil || *params.RuleId != id {
		t.Fatalf("missing bound request: %+v", params)
	}
	if _, ok := rules.BeginRemoval(original, id); ok {
		t.Fatal("the same confirmation submitted twice")
	}
	rules.Retire()
	if rules.FinishRemoval(request, original, errors.New("late")) || rules.View().ActionFailed {
		t.Fatal("a closed manager accepted a stale failure")
	}
}

func TestRuleListDiscardsRetiredRead(t *testing.T) {
	var rules Controller
	scope := Scope{Instance: "current", Epoch: 7}
	stale, _ := rules.BeginRead(scope)
	rules.Retire()
	current, _ := rules.BeginRead(scope)
	if rules.FinishRead(stale, scope, []protocol.PolicyRuleValue{{Id: "expired"}}, nil) {
		t.Fatal("a prior opening replaced the new rule list")
	}
	if !rules.FinishRead(current, scope, nil, errors.New("offline")) || !rules.View().Failed {
		t.Fatal("the current read's failure was lost")
	}
	retry, ok := rules.BeginRead(scope)
	if !ok || !rules.FinishRead(retry, scope, []protocol.PolicyRuleValue{{Id: "active"}}, nil) ||
		rules.View().Failed || len(rules.View().Rules) != 1 {
		t.Fatal("could not recover after retry")
	}
}
