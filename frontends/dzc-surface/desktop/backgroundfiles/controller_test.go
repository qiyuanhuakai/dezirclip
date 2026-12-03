package backgroundfiles

import (
	"context"
	"testing"
)

func TestSelectionKeepsOriginalScope(t *testing.T) {
	var controller Controller
	scope := Scope{ServiceInstanceId: "old", ExpectedEpoch: 7}
	selection := controller.Begin(scope)
	if selection == nil || controller.Begin(scope) != nil {
		t.Fatal("the original picker must remain the only pending selection")
	}
	result := selection.Apply(context.Background(), []string{"image.png"}, nil, 25,
		func(path string) (int64, error) {
			if path != "image.png" {
				t.Fatalf("file size requested for %q", path)
			}
			return 25, nil
		},
		func(_ context.Context, got Scope, path string) error {
			if got != scope || path != "image.png" {
				t.Fatalf("save received %v and %q", got, path)
			}
			return nil
		},
	)
	if result != (Result{Status: Saved, Path: "image.png"}) {
		t.Fatalf("unexpected result %v", result)
	}
	if controller.Finish(selection, Scope{ServiceInstanceId: "new", ExpectedEpoch: 7}) || controller.Busy() {
		t.Fatal("an old Host result must be rejected and the original selection released")
	}
}

func TestSelectionCancellationAndImageLimit(t *testing.T) {
	var controller Controller
	scope := Scope{ServiceInstanceId: "host", ExpectedEpoch: 1}
	first := controller.Begin(scope)
	controller.Cancel()
	current := controller.Begin(scope)
	if controller.Finish(first, scope) || !controller.Busy() {
		t.Fatal("a previous picker must not clear a newer selection")
	}
	result := current.Apply(context.Background(), []string{"huge.png"}, nil, 25,
		func(string) (int64, error) { return 26, nil },
		func(context.Context, Scope, string) error {
			t.Fatal("oversize file must not reach settings")
			return nil
		},
	)
	if result.Status != TooLarge || !controller.Finish(current, scope) || controller.Busy() {
		t.Fatalf("unexpected result %v", result)
	}
}
