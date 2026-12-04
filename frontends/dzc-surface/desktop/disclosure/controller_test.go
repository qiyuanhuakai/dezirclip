package disclosure

import (
	"context"
	"testing"

	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
)

func TestRevealRejectsLateRequestAndReplacementAuthority(t *testing.T) {
	var controller Controller[string]
	scope := Scope{Host: "host-a", Epoch: 4, Generation: 8}
	key := Key{ID: 9, Timestamp: 10}
	row := protocol.DesktopEntry{Id: key.ID, Timestamp: key.Timestamp}
	state := protocol.RuntimeState{ServiceInstanceId: scope.Host, PrivacyEpoch: scope.Epoch}
	first, _ := controller.Begin(t.Context(), key, scope, true, true)
	if first == nil || !first.Matches(row, state) || first.Parameters().ServiceInstanceId != scope.Host {
		t.Fatal("the original request did not bind the row and Host")
	}
	badRow := row
	badRow.Id++
	badTimestamp := row
	badTimestamp.Timestamp++
	if first.Matches(badRow, state) || first.Matches(badTimestamp, state) {
		t.Fatal("another row or version passed admission")
	}
	read, cancel := first.ReadContext()
	defer cancel()
	if _, outcome := controller.Begin(t.Context(), key, scope, true, true); outcome != Concealed || read.Err() != context.Canceled {
		t.Fatal("manual conceal did not retire the pending body")
	}
	next, _ := controller.Begin(t.Context(), key, scope, true, true)
	if next == nil || controller.Complete(first, scope, true, "old secret", true) != Ignored {
		t.Fatal("a late first reply touched the replacement request")
	}
	replacement := scope
	replacement.Host = "host-b"
	if controller.Complete(next, replacement, true, "old Host secret", true) != Concealed {
		t.Fatal("the same privacy epoch in another Host accepted the body")
	}
	if body, _, ok := controller.Lookup(key, replacement); ok || body != "" {
		t.Fatal("the replacement Host could read a retired body")
	}
}

func TestBatchKeepsOnlyCurrentReadyBodiesAfterDeletion(t *testing.T) {
	var controller Controller[string]
	scope := Scope{Host: "host", Epoch: 5, Generation: 10}
	shown, pending, excluded := Key{ID: 1}, Key{ID: 2}, Key{ID: 3}
	controller.StartBatch(scope)
	if req, _ := controller.Begin(t.Context(), shown, scope, false, false); req != nil {
		t.Fatal("bulk disclosure started without focus")
	}
	shownReq, _ := controller.Begin(t.Context(), shown, scope, true, false)
	pendingReq, _ := controller.Begin(t.Context(), pending, scope, true, false)
	failedReq, _ := controller.Begin(t.Context(), excluded, scope, true, false)
	if shownReq == nil || pendingReq == nil || failedReq == nil {
		t.Fatal("bulk mode did not start requests for the three visible rows")
	}
	if controller.Complete(shownReq, scope, true, "still visible", true) != Revealed ||
		controller.Complete(failedReq, scope, true, "", false) != Failed {
		t.Fatal("ready and failed rows lost their outcomes")
	}
	next := scope
	next.Generation++
	controller.RetainAfterDeletion(scope, next, map[int64]struct{}{pending.ID: {}})
	if controller.BatchAt(next) == nil || controller.Complete(pendingReq, next, true, "retired", true) != Ignored {
		t.Fatal("deletion lost the bulk choice or accepted a retired reply")
	}
	if req, _ := controller.Begin(t.Context(), excluded, next, true, false); req != nil {
		t.Fatal("the deletion retried a failed read automatically")
	}
	body, life, ok := controller.Lookup(shown, next)
	if !ok || body != "still visible" {
		t.Fatal("the verified deletion cleared an unaffected revealed row")
	}
	controller.Prune(map[Key]struct{}{})
	if life.Err() != context.Canceled || controller.Active(shown, next) {
		t.Fatal("an offscreen body retained its authorization")
	}
}
