package filetransfer

import (
	"context"
	"errors"
	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
	"testing"
)

func TestDragBindsAuthorizationAndDoesNotReplay(t *testing.T) {
	row := protocol.DesktopEntry{Id: 7, ContentType: "files"}
	v := DragView{State: protocol.RuntimeState{ServiceInstanceId: "service", PrivacyEpoch: 3}, Generation: 5, Concealed: true, CanReveal: true}
	for _, change := range []func(*DragView){
		func(a *DragView) { a.State.ServiceInstanceId = "" }, func(a *DragView) { a.Generation++ },
		func(a *DragView) { a.Failed = true }, func(a *DragView) { a.Busy = true }, func(a *DragView) { a.CanReveal = false },
	} {
		bad := v
		change(&bad)
		if _, ok := PrepareDrag(row, 5, bad); ok {
			t.Fatal("invalid drag accepted")
		}
	}
	req, ok := PrepareDrag(row, 5, v)
	if !ok {
		t.Fatal("authorized drag denied")
	}
	unknown := errors.New("unknown outcome")
	count := 0
	send := func(_ context.Context, p protocol.FileDragParams) error {
		count++
		if p.Id != 7 || p.ServiceInstanceId != "service" || p.ExpectedEpoch != 3 || !p.Reveal {
			t.Fatal(p)
		}
		return unknown
	}
	err := req.Run(context.Background(), send)
	if !req.NotifyFailure(v, err) || req.NotifyFailure(v, context.Canceled) {
		t.Fatal("incorrect failure reporting")
	}
	if !errors.Is(req.Run(context.Background(), send), context.Canceled) || count != 1 {
		t.Fatal("replayed")
	}
	for _, change := range []func(*DragView){
		func(a *DragView) { a.State.ServiceInstanceId = "next" }, func(a *DragView) { a.Generation++ },
		func(a *DragView) { a.State.PrivacyEpoch++ }, func(a *DragView) { a.CanReveal = false },
	} {
		stale := v
		change(&stale)
		if req.Current(stale) || req.NotifyFailure(stale, unknown) {
			t.Fatal("stale drag")
		}
	}
}
