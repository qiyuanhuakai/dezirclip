package themefiles

import (
	"context"
	"reflect"
	"testing"
)

func TestThemeDialogBelongsToOriginalHost(t *testing.T) {
	var controller Controller
	original := Scope{ServiceInstanceId: "original", ExpectedEpoch: 4}
	replacement := Scope{ServiceInstanceId: "replacement", ExpectedEpoch: 4}
	target := Target{ID: "selected", Name: "Selected theme"}
	old := controller.Begin(Remove, target, original)
	if old == nil || controller.BeginWrite(old, replacement, true) {
		t.Fatal("replacement Host inherited a pending confirmation")
	}
	if controller.Finish(old, replacement) || controller.Busy() {
		t.Fatal("stale dialog left the controller busy or produced a result")
	}
	active := controller.Begin(Remove, target, replacement)
	if active == nil || !controller.BeginWrite(active, replacement, true) || controller.BeginWrite(active, replacement, true) {
		t.Fatal("current confirmation was missing or dispatched twice")
	}
	if controller.Finish(old, replacement) || !controller.Busy() {
		t.Fatal("a retired request invalidated the current operation")
	}
	if !controller.Finish(active, replacement) || controller.Busy() {
		t.Fatal("confirmed result did not complete")
	}
}

func TestImportUsesSameScopeThroughActivation(t *testing.T) {
	for _, cancelBeforeChoice := range []bool{false, true} {
		scope := Scope{ServiceInstanceId: "theme-host", ExpectedEpoch: 5}
		var controller Controller
		request := controller.Begin(Import, Target{}, scope)
		if !controller.BeginWrite(request, scope, true) {
			t.Fatal("theme import did not start")
		}
		ctx, cancel := context.WithCancel(t.Context())
		var operations []string
		result := request.Apply(ctx, "/original.json", Effects{
			Import: func(_ context.Context, path string, original Scope) (string, error) {
				if original != scope {
					t.Fatal("import did not preserve the chooser's scope")
				}
				operations = append(operations, "import "+path)
				if cancelBeforeChoice {
					cancel()
				}
				return "fixture", nil
			},
			Choose: func(_ context.Context, value string, original Scope) error {
				if original != scope {
					t.Fatal("activation did not preserve the import scope")
				}
				operations = append(operations, "choose "+value)
				return nil
			},
		})
		cancel()
		want := []string{"import /original.json", "choose custom:fixture"}
		notice := Imported
		if cancelBeforeChoice {
			want = want[:1]
			notice = ApplyFailed
		}
		if !reflect.DeepEqual(operations, want) || result != (Result{Notice: notice, Refresh: true}) {
			t.Fatalf("operations %v, result %+v, want %v and notice %v", operations, result, want, notice)
		}
	}
}
