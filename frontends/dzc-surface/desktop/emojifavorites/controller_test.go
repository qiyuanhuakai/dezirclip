package emojifavorites

import (
	"context"
	"errors"
	"slices"
	"testing"
)

func TestMutationRetiresAnOlderReadAndPreservesImportOrder(t *testing.T) {
	scope := Scope{Instance: "original", Epoch: 3}
	var model Controller
	read, ok := model.BeginRead(scope)
	if !ok {
		t.Fatal("initial list read was rejected")
	}
	change, ok := model.BeginChange(scope, `["old.png"]`)
	if !ok {
		t.Fatal("import was rejected")
	}
	if model.FinishRead(read, scope, []string{"stale.png"}, "", nil) {
		t.Fatal("a superseded read changed the visible list")
	}
	var inputs []string
	var saved string
	check := func(actual Scope) {
		if actual != scope {
			t.Fatalf("request rebound to %+v", actual)
		}
	}
	badImage := errors.New("invalid image")
	port := Port{
		List: func(_ context.Context, actual Scope) ([]string, error) {
			check(actual)
			return []string{"imported.png", "old.png"}, nil
		},
		Mutate: func(_ context.Context, actual Scope, action, path string) (string, error) {
			check(actual)
			if action != "import" {
				t.Fatalf("unexpected action %q", action)
			}
			inputs = append(inputs, path)
			if path == "bad.png" {
				return "", badImage
			}
			return "imported.png", nil
		},
		SaveOrder: func(_ context.Context, actual Scope, order string) error {
			check(actual)
			saved = order
			return nil
		},
	}
	paths, err := change.Run(context.Background(), port, "import", []string{"new.png", "new.png", "bad.png"})
	if !slices.Equal(inputs, []string{"new.png", "bad.png"}) || !errors.Is(err, badImage) ||
		!slices.Equal(paths, []string{"old.png", "imported.png"}) || saved != `["old.png","imported.png"]` {
		t.Fatalf("incorrect partial import: %v, %v, %v, %s", inputs, paths, err, saved)
	}
	if !model.FinishChange(change, scope, paths) || !model.Ready() || model.Path(1) != "imported.png" {
		t.Fatal("completed import did not publish the saved order")
	}
}

func TestFavoritesRejectResultsAfterHostSwitchAtTheSameEpoch(t *testing.T) {
	original := Scope{Instance: "old-host", Epoch: 3}
	next := Scope{Instance: "new-host", Epoch: 3}
	var model Controller
	change, ok := model.BeginChange(original, "")
	if !ok || !model.Sync(next) {
		t.Fatal("could not switch the fixture's Host")
	}
	if model.FinishChange(change, next, []string{"old.png"}) || model.Count() != 0 {
		t.Fatal("an import result was carried into another Host")
	}
}
