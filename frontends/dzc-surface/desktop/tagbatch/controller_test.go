package tagbatch

import (
	"slices"
	"testing"
)

func TestConfirmationBindsSelectedQueryAndCurrentOwner(t *testing.T) {
	scope := Scope{Tag: "Work", Query: "needle", Instance: "host-a", Generation: 3, Revision: 6, Epoch: 4}
	for name, change := range map[string]func(*Scope){
		"another query":  func(s *Scope) { s.Query = "other" },
		"another tag":    func(s *Scope) { s.Tag = "Other" },
		"another host":   func(s *Scope) { s.Instance = "host-b" },
		"privacy change": func(s *Scope) { s.Epoch++ },
		"history change": func(s *Scope) { s.Revision++ },
		"view reopened":  func(s *Scope) { s.Generation++ },
		"current view":   func(*Scope) {},
	} {
		t.Run(name, func(t *testing.T) {
			var model Controller
			model.SetEnabled(true, scope.Generation)
			model.ToggleAll()
			model.Toggle(11)
			model.Toggle(7)
			confirmation := model.Prepare(scope, 185)
			if confirmation == nil || confirmation.Count() != 183 || !confirmation.All() {
				t.Fatalf("unexpected confirmation: %+v", confirmation)
			}
			current := scope
			change(&current)
			request, ok := model.Dispatch(confirmation, current)
			if current != scope {
				if ok {
					t.Fatalf("dispatched stale confirmation: %+v", request)
				}
				return
			}
			if !ok || request.Scope != "all" || request.Query == nil || *request.Query != scope.Query ||
				request.Name != scope.Tag || request.ServiceInstanceId != scope.Instance ||
				request.ExpectedEpoch != scope.Epoch || !slices.Equal(request.Ids, []int64{7, 11}) {
				t.Fatalf("unexpected request: %+v, accepted=%v", request, ok)
			}
			if _, ok := model.Dispatch(confirmation, current); ok {
				t.Fatal("dispatched the same confirmation twice")
			}
			if !model.Complete(confirmation) || model.Count(185) != 0 {
				t.Fatal("completed action left a selection")
			}
		})
	}
}
