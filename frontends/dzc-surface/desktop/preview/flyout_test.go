package preview

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/qiyuanhuakai/dezirclip/clients/go/client"
	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
)

func TestFlyoutRetiresReadsAndPinCallbacksWithTheirPresentation(t *testing.T) {
	var f Flyout
	first := protocol.DesktopEntryParams{Id: 21, ServiceInstanceId: "original-host", ExpectedEpoch: 7}
	older, accepted := f.Replace(1, first, true)
	if !accepted || !f.Current(older) || older.Params().ServiceInstanceId != first.ServiceInstanceId {
		t.Fatal("the first presentation did not keep its authority")
	}
	next := first
	next.ServiceInstanceId = "replacement-host"
	current, accepted := f.Replace(2, next, true)
	if !accepted || !f.Current(current) || f.Current(older) || !errors.Is(older.Context().Err(), context.Canceled) {
		t.Fatal("replacing the presentation did not retire its read and callbacks")
	}
	if current.Params().ServiceInstanceId != next.ServiceInstanceId || older.Params().ServiceInstanceId != first.ServiceInstanceId {
		t.Fatal("a reused entry ID adopted the wrong Host")
	}
	if _, accepted := f.Replace(1, first, true); accepted || !f.Current(current) {
		t.Fatal("a late request replaced the current preview")
	}
	if hidden, accepted := f.Replace(3, next, false); !accepted || hidden != nil || f.EntryID() != 0 || f.Current(current) {
		t.Fatal("hiding did not revoke the active preview")
	}
	f.Clear()
	if _, accepted := f.Replace(3, next, true); accepted {
		t.Fatal("clear let the last event reopen the preview")
	}
}

type snapshotFixture struct {
	entryState, iconState, liveState protocol.RuntimeState
	entry                            protocol.DesktopEntry
	bodyArgs                         protocol.DesktopEntryParams
	methods                          []protocol.Method
	reads                            []string
}

func (f *snapshotFixture) Call(_ context.Context, method protocol.Method, params any, _ string, result any) error {
	f.methods = append(f.methods, method)
	switch method {
	case protocol.MethodDesktopHistoryGet:
		f.bodyArgs = params.(protocol.DesktopEntryParams)
		result.(*protocol.BodySnapshot).State = f.entryState
	case protocol.MethodDesktopHistorySourceIcon:
		result.(*protocol.BodySnapshot).State = f.iconState
	case protocol.MethodHealth:
		*result.(*protocol.RuntimeState) = f.liveState
	default:
		return client.ErrProtocol
	}
	return nil
}

func (f *snapshotFixture) ReadSnapshot(_ context.Context, _ protocol.BodySnapshot, schema string, result any) error {
	f.reads = append(f.reads, schema)
	switch schema {
	case "DesktopEntry":
		*result.(*protocol.DesktopEntry) = f.entry
	case "SourceAppIcon":
		icon := "icon-data"
		result.(*protocol.SourceAppIcon).Src = &icon
	default:
		return client.ErrProtocol
	}
	return nil
}

func TestPreviewContentDoesNotDependOnTheSourceIcon(t *testing.T) {
	state := protocol.RuntimeState{ServiceInstanceId: "original-host", PrivacyEpoch: 3, HistoryRevision: 8}
	fixture := &snapshotFixture{
		entryState: state, iconState: state, liveState: state,
		entry: protocol.DesktopEntry{Id: 4, Content: "Authorized body"},
	}
	request := protocol.DesktopEntryParams{Id: 4, ServiceInstanceId: state.ServiceInstanceId, ExpectedEpoch: state.PrivacyEpoch}
	ctx := t.Context()
	row, stamped, err := ReadContent(ctx, fixture, request, false)
	if err != nil || row.Content != "Authorized body" || VerifyCurrent(ctx, fixture, stamped, false) != nil {
		t.Fatalf("content failed: %v", err)
	}
	if fixture.bodyArgs.ThumbnailDimension == nil || *fixture.bodyArgs.ThumbnailDimension != 560 ||
		!slices.Equal(fixture.methods, []protocol.Method{protocol.MethodDesktopHistoryGet, protocol.MethodHealth}) {
		t.Fatalf("hover content used the wrong size or fetched the icon first: %v", fixture.methods)
	}
	if icon := ReadSourceIcon(ctx, fixture, request); icon != "icon-data" {
		t.Fatalf("valid optional icon lost: %q", icon)
	}
	fixture.iconState.ServiceInstanceId = "retired"
	before := len(fixture.reads)
	if ReadSourceIcon(ctx, fixture, request) != "" || len(fixture.reads) != before {
		t.Fatal("an icon from a retired Host was read")
	}
	request.Reveal = true
	before = len(fixture.methods)
	if ReadSourceIcon(ctx, fixture, request) != "" || len(fixture.methods) != before {
		t.Fatal("protected preview requested optional source metadata")
	}
}

func TestPreviewChecksHostEpochAndPinnedHistoryRevision(t *testing.T) {
	state := protocol.RuntimeState{ServiceInstanceId: "current", PrivacyEpoch: 3, HistoryRevision: 8}
	fixture := &snapshotFixture{entryState: state, liveState: state, entry: protocol.DesktopEntry{Id: 6}}
	request := protocol.DesktopEntryParams{Id: 6, ServiceInstanceId: state.ServiceInstanceId, ExpectedEpoch: state.PrivacyEpoch}
	fixture.entryState.ServiceInstanceId = "retired"
	if _, _, err := ReadContent(t.Context(), fixture, request, true); !errors.Is(err, client.ErrProtocol) || len(fixture.reads) != 0 {
		t.Fatal("a retired Host supplied the body")
	}
	fixture.liveState.HistoryRevision++
	if VerifyCurrent(t.Context(), fixture, state, false) != nil ||
		!errors.Is(VerifyCurrent(t.Context(), fixture, state, true), client.ErrProtocol) {
		t.Fatal("pinned preview did not require the original history revision")
	}
	fixture.liveState.PrivacyEpoch++
	if !errors.Is(VerifyCurrent(t.Context(), fixture, state, false), client.ErrProtocol) {
		t.Fatal("hover preview accepted an expired privacy epoch")
	}
}
