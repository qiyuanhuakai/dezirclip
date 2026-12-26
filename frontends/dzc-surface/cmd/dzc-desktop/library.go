package main

import (
	"context"
	"encoding/json"

	"github.com/qiyuanhuakai/dezirclip/clients/go/client"
	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/internal/desktop/application"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/internal/desktop/webbridge"
)

// Library adapts authenticated Host results to desktop callers and the Web bridge contract.
type Library struct {
	owner *client.Client
}

func (l *Library) Status(ctx context.Context) (protocol.ServiceStatus, error) {
	return application.PrivacyStatus(ctx, l.owner, nil)
}

func (l *Library) Platform(ctx context.Context) (application.PlatformReport, error) {
	return application.Platform(ctx, l.owner)
}

func (l *Library) SetPrivacy(ctx context.Context, params protocol.PrivacySetParams) (protocol.ServiceStatus, error) {
	return application.SetPrivacy(ctx, l.owner, params)
}

func (l *Library) SetPrivacyOwned(ctx context.Context, params protocol.DesktopPrivacySetParams) (protocol.DesktopRuntimeValue, error) {
	return application.SetPrivacyOwned(ctx, l.owner, params)
}

func (l *Library) SetPrivacyHotkey(ctx context.Context, hotkey string) (string, error) {
	return application.SetPrivacyHotkey(ctx, l.owner, hotkey)
}

func (l *Library) reader() application.LibraryReader {
	if desktopTimingEnabled() {
		return application.NewLibraryReader(l.owner, desktopSnapshotTiming).WithAppearance(prepareNativeAppearance)
	}
	return application.NewLibraryReader(l.owner, nil).WithAppearance(prepareNativeAppearance)
}

func (l *Library) bridgeHistory() webbridge.History {
	return webbridge.History{Reader: l.reader()}
}

func (l *Library) Page(ctx context.Context, params protocol.DesktopPageParams, epoch uint64) ([]webbridge.Entry, error) {
	expected := l.owner.Hello().State
	expected.PrivacyEpoch = epoch
	return l.bridgeHistory().Page(ctx, params, expected)
}

func (l *Library) TagPage(ctx context.Context, params protocol.DesktopTagPageParams) (webbridge.TagPage, error) {
	params.ServiceInstanceId = l.owner.Hello().State.ServiceInstanceId
	return l.bridgeHistory().TagPage(ctx, params)
}

func (l *Library) Entry(ctx context.Context, params protocol.DesktopEntryParams) (webbridge.Entry, error) {
	return l.bridgeHistory().Entry(ctx, params)
}

func (l *Library) OpenEntry(ctx context.Context, params protocol.ExternalOpenParams) error {
	return application.OpenEntry(ctx, l.owner, params)
}

func (l *Library) ShareEntry(ctx context.Context, params protocol.ShareEntryParams) (bool, error) {
	return application.ShareEntry(ctx, l.owner, params)
}

func (l *Library) Summary(ctx context.Context, params protocol.DesktopEntryParams) (webbridge.Entry, error) {
	return l.bridgeHistory().Summary(ctx, params)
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

func (l *Library) EditTag(ctx context.Context, action, name, newName string, scope protocol.LibraryStateParams) error {
	return application.EditTag(ctx, l.owner, action, name, newName, scope)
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
	return l.MovePin(ctx, protocol.LibraryStateParams{
		ServiceInstanceId: state.ServiceInstanceId, ExpectedEpoch: state.PrivacyEpoch,
	}, move)
}

func (l *Library) MovePin(ctx context.Context, scope protocol.LibraryStateParams, move protocol.LibraryPinMove) error {
	return application.MovePin(ctx, l.owner, scope, move)
}

func (l *Library) DeleteTagEntries(ctx context.Context, params protocol.LibraryTagBatchParams) (uint64, error) {
	return application.DeleteTagEntries(ctx, l.owner, params)
}

func (l *Library) DeleteTagWithContents(ctx context.Context, name string, epoch uint64) (uint64, error) {
	return application.DeleteTagWithContents(ctx, l.owner, name, epoch)
}

func (l *Library) Preferences(ctx context.Context) (json.RawMessage, error) {
	return l.reader().CurrentPreferencesJSON(ctx)
}

func (l *Library) PasteQueue(ctx context.Context, epoch uint64) ([]int64, error) {
	return application.PasteQueue(ctx, l.owner, epoch)
}

func (l *Library) PasteQueueStatusOwned(ctx context.Context, params protocol.LibraryStateParams) (protocol.QueueStatus, error) {
	return application.ReadQueueStatus(ctx, l.owner.DesktopCall, params)
}

func (l *Library) ClearPasteQueueOwned(ctx context.Context, params protocol.QueueReplaceParams) error {
	if params.ExpectedRevision == nil || len(params.Ids) != 0 {
		return client.ErrProtocol
	}
	return l.edit(ctx, protocol.MethodDesktopQueueSet, params)
}

func (l *Library) ConfigurePasteQueueOwned(ctx context.Context, params protocol.QueueSettingParams) error {
	return l.edit(ctx, protocol.MethodDesktopQueueConfigure, params)
}

func (l *Library) SetPasteQueue(ctx context.Context, epoch uint64, ids []int64) error {
	return application.SetPasteQueue(ctx, l.owner, epoch, ids)
}

func (l *Library) SetSetting(ctx context.Context, key, value string, epoch uint64) error {
	return application.SetSetting(ctx, l.owner, key, value, epoch)
}

func (l *Library) setSettingOwned(ctx context.Context, key, value string, scope protocol.LibraryStateParams) error {
	return application.SetSettingOwned(ctx, l.owner, key, value, scope)
}

func (l *Library) SavePrivacyText(ctx context.Context, params protocol.CaptureSettingParams) error {
	if params.ExpectedValue == nil {
		return client.ErrProtocol
	}
	return l.edit(ctx, protocol.MethodDesktopSettingsCaptureSet, params)
}

func (l *Library) SourceIcon(ctx context.Context, params protocol.DesktopEntryParams) (*string, error) {
	return l.reader().SourceIcon(ctx, params)
}
