package main

import (
	"context"
	"encoding/json"

	"github.com/qiyuanhuakai/dezirclip/clients/go/client"
	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/internal/desktop/application"
)

// Library adapts authenticated Host results to desktop callers and the Web bridge contract.
type Library struct {
	owner *client.Client
}

type hostedEntry struct {
	protocol.DesktopEntry
	Instance string `json:"host_instance_id"`
}

func (l *Library) Status(ctx context.Context) (protocol.ServiceStatus, error) {
	return application.PrivacyStatus(ctx, l.owner, nil)
}

func (l *Library) Platform(ctx context.Context) (json.RawMessage, error) {
	return application.Platform(ctx, l.owner)
}

func (l *Library) SetPrivacy(ctx context.Context, params protocol.PrivacySetParams) (protocol.ServiceStatus, error) {
	return application.SetPrivacy(ctx, l.owner, params)
}

func (l *Library) SetPrivacyHotkey(ctx context.Context, hotkey string) (string, error) {
	return application.SetPrivacyHotkey(ctx, l.owner, hotkey)
}

func (l *Library) reader() application.LibraryReader {
	if desktopTimingEnabled() {
		return application.NewLibraryReader(l.owner, desktopSnapshotTiming)
	}
	return application.NewLibraryReader(l.owner, nil)
}

func (l *Library) Page(ctx context.Context, params protocol.DesktopPageParams, epoch uint64) ([]hostedEntry, error) {
	expected := l.owner.Hello().State
	expected.PrivacyEpoch = epoch
	entries, state, err := l.reader().HistoryPage(ctx, params, expected)
	if err != nil {
		return nil, err
	}
	return hostedRows(entries, state.ServiceInstanceId), nil
}

func hostedRows(entries []protocol.DesktopEntry, instance string) []hostedEntry {
	rows := make([]hostedEntry, len(entries))
	for i, entry := range entries {
		rows[i] = hostedEntry{entry, instance}
	}
	return rows
}

type tagPage struct {
	Items      []hostedEntry `json:"items"`
	Total      uint64        `json:"total"`
	HasMore    bool          `json:"has_more"`
	NextOffset *uint32       `json:"next_offset"`
}

func (l *Library) TagPage(ctx context.Context, params protocol.DesktopTagPageParams) (tagPage, error) {
	params.ServiceInstanceId = l.owner.Hello().State.ServiceInstanceId
	page, state, err := l.reader().TagPage(ctx, params)
	if err != nil {
		return tagPage{}, err
	}
	return tagPage{hostedRows(page.Items, state.ServiceInstanceId), page.Total, page.HasMore, page.NextOffset}, nil
}

func (l *Library) Entry(ctx context.Context, params protocol.DesktopEntryParams) (hostedEntry, error) {
	entry, state, err := l.reader().Entry(ctx, params)
	return hostedEntry{entry, state.ServiceInstanceId}, err
}

func (l *Library) OpenEntry(ctx context.Context, params protocol.ExternalOpenParams) error {
	return application.OpenEntry(ctx, l.owner, params)
}

func (l *Library) ShareEntry(ctx context.Context, params protocol.ShareEntryParams) (bool, error) {
	return application.ShareEntry(ctx, l.owner, params)
}

func (l *Library) Summary(ctx context.Context, params protocol.DesktopEntryParams) (hostedEntry, error) {
	entry, state, err := l.reader().Summary(ctx, params)
	return hostedEntry{entry, state.ServiceInstanceId}, err
}

func (l *Library) TagCounts(ctx context.Context, epoch uint64) (json.RawMessage, error) {
	return l.reader().TagCounts(ctx, epoch)
}

func (l *Library) MutateEntry(ctx context.Context, params protocol.DesktopMutationParams) (int64, error) {
	return application.MutateEntry(ctx, l.owner, params)
}

func (l *Library) AddManual(ctx context.Context, content string, params protocol.ManualEntryParams) (int64, error) {
	return application.AddManual(ctx, l.owner, content, params)
}

func (l *Library) TagColors(ctx context.Context, epoch uint64) (json.RawMessage, error) {
	return l.reader().TagColors(ctx, epoch)
}

func (l *Library) EditTag(ctx context.Context, action string, name string, newName string, epoch uint64) error {
	return application.EditTag(ctx, l.owner, action, name, newName, epoch)
}

func (l *Library) edit(ctx context.Context, method protocol.Method, params any) error {
	return application.ApplyOperation(ctx, l.owner, method, params)
}

func (l *Library) ClearHistory(ctx context.Context, epoch uint64) error {
	return application.ClearHistory(ctx, l.owner, epoch)
}

func (l *Library) SetWindowPinned(ctx context.Context, pinned bool, epoch uint64) error {
	return application.SetWindowPinned(ctx, l.owner, pinned, epoch)
}

func (l *Library) ReorderPins(ctx context.Context, pairs [][2]int64, epoch uint64) error {
	return application.ReorderPins(ctx, l.owner, pairs, epoch)
}

func (l *Library) movePin(ctx context.Context, state protocol.RuntimeState, move protocol.LibraryPinMove) error {
	return application.MovePin(ctx, l.owner, state, move)
}

func (l *Library) DeleteTagEntries(ctx context.Context, params protocol.LibraryTagBatchParams) (uint64, error) {
	return application.DeleteTagEntries(ctx, l.owner, params)
}

func (l *Library) DeleteTagWithContents(ctx context.Context, name string, epoch uint64) (uint64, error) {
	return application.DeleteTagWithContents(ctx, l.owner, name, epoch)
}

func (l *Library) Preferences(ctx context.Context) (json.RawMessage, error) {
	status, err := l.Status(ctx)
	if err != nil {
		return nil, err
	}
	return l.preferences(ctx, status.State)
}

func (l *Library) preferences(ctx context.Context, state protocol.RuntimeState) (json.RawMessage, error) {
	return l.reader().Preferences(ctx, state)
}

func (l *Library) PasteQueue(ctx context.Context, epoch uint64) ([]int64, error) {
	return application.PasteQueue(ctx, l.owner, epoch)
}

func (l *Library) queueStatus(ctx context.Context, state protocol.RuntimeState) (protocol.QueueStatus, error) {
	params := protocol.LibraryStateParams{ServiceInstanceId: state.ServiceInstanceId, ExpectedEpoch: state.PrivacyEpoch}
	return application.ReadQueueStatus(ctx, l.owner.DesktopCall, params)
}

func (l *Library) SetPasteQueue(ctx context.Context, epoch uint64, ids []int64) error {
	return application.SetPasteQueue(ctx, l.owner, epoch, ids)
}

func (l *Library) SetSetting(ctx context.Context, key, value string, epoch uint64) error {
	return application.SetSetting(ctx, l.owner, key, value, epoch)
}

func (l *Library) SourceIcon(ctx context.Context, params protocol.DesktopEntryParams) (*string, error) {
	return l.reader().SourceIcon(ctx, params)
}
