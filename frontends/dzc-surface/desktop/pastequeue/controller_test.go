package pastequeue

import (
	"errors"
	"testing"

	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
)

func TestQueueEventsRetireReadsAndGateClearing(t *testing.T) {
	var queue Controller
	queue.Bind(protocol.RuntimeState{ServiceInstanceId: "profile", PrivacyEpoch: 7})
	old := queue.BeginRead()
	if !queue.Observe("paste_queue_changed:3") {
		t.Fatal("queue event was not recognized")
	}
	queue.FinishRead(old, protocol.QueueStatus{}, errors.New("stale failure"))
	if view := queue.View(); view.Count != 3 || view.Failed || !view.NeedsRead || view.CanClear {
		t.Fatalf("stale read changed the queue or cleared its version gate: %+v", view)
	}
	read := queue.BeginRead()
	queue.FinishRead(read, protocol.QueueStatus{Count: 3, Revision: "observed queue"}, nil)
	clear := queue.BeginClear()
	if clear == nil || clear.Params.ServiceInstanceId != "profile" || clear.Params.ExpectedEpoch != 7 ||
		clear.Params.ExpectedRevision == nil || *clear.Params.ExpectedRevision != "observed queue" {
		t.Fatalf("clear did not retain the observed queue authority: %+v", clear)
	}
	if queue.BeginClear() != nil {
		t.Fatal("duplicate clear accepted")
	}
	queue.Observe("paste_queue_changed:4")
	queue.FinishClear(clear, errors.New("HistoryRevisionChanged"))
	if view := queue.View(); !view.ClearFailed || view.Count != 4 || !view.NeedsRead || view.CanClear {
		t.Fatalf("failed clear was not reconciled without erasing the new count: %+v", view)
	}
}

func TestQueueDropsPreviousHostReceiptsAtTheSameEpoch(t *testing.T) {
	var queue Controller
	queue.Bind(protocol.RuntimeState{ServiceInstanceId: "before", PrivacyEpoch: 7})
	queue.FinishRead(queue.BeginRead(), protocol.QueueStatus{Count: 3, Revision: "previous"}, nil)
	old := queue.BeginClear()
	queue.Bind(protocol.RuntimeState{ServiceInstanceId: "after", PrivacyEpoch: 7})
	queue.FinishRead(queue.BeginRead(), protocol.QueueStatus{Count: 2, Revision: "replacement"}, nil)
	if queue.FinishClear(old, nil) || queue.View().Count != 2 || !queue.View().CanClear {
		t.Fatalf("old clear advanced a new Host: %+v", queue.View())
	}
}
