package application

import (
	"context"
	"github.com/MoeForge/moego/base64"
	"github.com/MoeForge/moego/json"
	"errors"

	"github.com/qiyuanhuakai/dezirclip/clients/go/client"
	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
)

// MutateEntry uses the identity and privacy epoch of the row the user acted on.
func MutateEntry(ctx context.Context, owner *client.Client, params protocol.DesktopMutationParams) (int64, error) {
	if params.ServiceInstanceId != owner.Hello().State.ServiceInstanceId || params.Id == 0 {
		return 0, client.ErrProtocol
	}
	switch params.Action {
	case "pin", "tags", "edit", "delete":
	default:
		return 0, client.ErrProtocol
	}
	var result protocol.DesktopMutationResult
	err := owner.DesktopCall(ctx, protocol.MethodDesktopHistoryMutate, params, "DesktopMutationResult", &result)
	if err == nil && (!result.Performed || result.Id == 0) {
		return 0, client.ErrProtocol
	}
	return result.Id, err
}

const maxManualEntryBytes = 32 * 1024 * 1024

func AddManual(ctx context.Context, owner *client.Client, content string, params protocol.ManualEntryParams) (int64, error) {
	if len(content) > maxManualEntryBytes {
		return 0, errors.New("ManualEntryTooLarge")
	}
	instance := owner.Hello().State.ServiceInstanceId
	if params.ServiceInstanceId != "" && params.ServiceInstanceId != instance {
		return 0, client.ErrProtocol
	}
	params.ServiceInstanceId = instance
	host, err := owner.DesktopConnection(ctx)
	if err != nil {
		return 0, err
	}
	defer host.Close()
	var begin protocol.CaptureBeginResult
	if err := host.Call(ctx, protocol.MethodDesktopHistoryManualBegin, params, "CaptureBeginResult", &begin); err != nil {
		return 0, err
	}
	if begin.CaptureId == nil || begin.State.ServiceInstanceId != params.ServiceInstanceId || begin.State.PrivacyEpoch != params.ExpectedEpoch {
		return 0, client.ErrProtocol
	}
	if err := writeCaptureBody(ctx, host, *begin.CaptureId, content); err != nil {
		return 0, err
	}
	var saved protocol.DesktopMutationResult
	if err := host.Call(ctx, protocol.MethodDesktopHistoryManualFinish, protocol.ManualEntryFinish{CaptureId: *begin.CaptureId}, "DesktopMutationResult", &saved); err != nil {
		return 0, err
	}
	if !saved.Performed || saved.Id <= 0 {
		return 0, client.ErrProtocol
	}
	return saved.Id, nil
}

func ImportForegroundClipboard(ctx context.Context, owner *client.Client, state protocol.RuntimeState,
	read func() ([]protocol.ClipboardRepresentation, error)) (bool, error) {
	host, err := owner.DesktopConnection(ctx)
	if err != nil {
		return false, err
	}
	defer host.Close()
	var begin protocol.CaptureBeginResult
	params := protocol.LibraryStateParams{ServiceInstanceId: state.ServiceInstanceId, ExpectedEpoch: state.PrivacyEpoch}
	if err := host.Call(ctx, protocol.MethodDesktopClipboardImportBegin, params, "CaptureBeginResult", &begin); err != nil {
		return false, err
	}
	if begin.State.ServiceInstanceId != params.ServiceInstanceId || begin.State.PrivacyEpoch != params.ExpectedEpoch {
		return false, client.ErrProtocol
	}
	if begin.CaptureId == nil {
		return false, errors.New("PrivacySessionActive")
	}
	formats, err := read()
	finish := protocol.ManualEntryFinish{CaptureId: *begin.CaptureId}
	if err != nil || len(formats) == 0 {
		var cancelled protocol.OperationResult
		_ = host.Call(ctx, protocol.MethodDesktopClipboardImportFinish, finish, "OperationResult", &cancelled)
		return false, err
	}
	payload, err := json.Marshal(formats)
	if err != nil {
		return false, err
	}
	if err := writeCaptureBody(ctx, host, *begin.CaptureId, payload); err != nil {
		return false, err
	}
	var result protocol.OperationResult
	err = host.Call(ctx, protocol.MethodDesktopClipboardImportFinish, finish, "OperationResult", &result)
	return result.Performed, err
}

func writeCaptureBody[Body string | []byte](ctx context.Context, host *client.Client, id string, body Body) error {
	const chunkSize = 192 * 1024
	for offset := 0; offset < len(body); offset += chunkSize {
		chunk := body[offset:min(offset+chunkSize, len(body))]
		write := protocol.CaptureWriteParams{CaptureId: id, Offset: uint32(offset), DataBase64: base64.StdEncoding.EncodeToString([]byte(chunk))}
		var result protocol.OperationResult
		if err := host.Call(ctx, protocol.MethodDesktopCaptureWrite, write, "OperationResult", &result); err != nil {
			return err
		}
		if !result.Performed {
			return client.ErrProtocol
		}
	}
	return nil
}

func OpenEntry(ctx context.Context, owner *client.Client, params protocol.ExternalOpenParams) error {
	if params.ServiceInstanceId != owner.Hello().State.ServiceInstanceId || params.Id <= 0 {
		return client.ErrProtocol
	}
	var result protocol.OperationResult
	if err := owner.DesktopCall(ctx, protocol.MethodDesktopHistoryOpen, params, "OperationResult", &result); err != nil {
		return err
	}
	if !result.Performed {
		return client.ErrProtocol
	}
	return nil
}

func ShareEntry(ctx context.Context, owner *client.Client, params protocol.ShareEntryParams) (bool, error) {
	if params.ServiceInstanceId != owner.Hello().State.ServiceInstanceId || params.Id == 0 {
		return false, client.ErrProtocol
	}
	var result protocol.OperationResult
	err := owner.DesktopCall(ctx, protocol.MethodDesktopHistoryShare, params, "OperationResult", &result)
	return result.Performed, err
}

func EditTag(ctx context.Context, owner *client.Client, action, name, newName string, scope protocol.LibraryStateParams) error {
	if scope.ServiceInstanceId == "" || scope.ServiceInstanceId != owner.Hello().State.ServiceInstanceId {
		return client.ErrProtocol
	}
	var method protocol.Method
	var params any = protocol.LibraryTagParams{ServiceInstanceId: scope.ServiceInstanceId, ExpectedEpoch: scope.ExpectedEpoch, Name: name}
	switch action {
	case "create":
		method = protocol.MethodDesktopTagsCreate
	case "remove":
		method = protocol.MethodDesktopTagsRemove
	case "rename":
		method = protocol.MethodDesktopTagsRename
		params = protocol.LibraryRenameParams{ServiceInstanceId: scope.ServiceInstanceId, ExpectedEpoch: scope.ExpectedEpoch, Name: name, NewName: newName}
	default:
		return client.ErrProtocol
	}
	return ApplyOperation(ctx, owner, method, params)
}

func ClearHistory(ctx context.Context, owner *client.Client, epoch uint64) error {
	return ApplyOperation(ctx, owner, protocol.MethodDesktopHistoryClear, protocol.LibraryStateParams{
		ServiceInstanceId: owner.Hello().State.ServiceInstanceId, ExpectedEpoch: epoch,
	})
}

func ReorderPins(ctx context.Context, owner *client.Client, pairs [][2]int64, epoch uint64) error {
	orders := make([]protocol.LibraryPinOrder, len(pairs))
	for i, pair := range pairs {
		orders[i] = protocol.LibraryPinOrder{Id: pair[0], Order: pair[1]}
	}
	return ApplyOperation(ctx, owner, protocol.MethodDesktopHistoryReorder, protocol.LibraryOrderParams{
		ServiceInstanceId: owner.Hello().State.ServiceInstanceId, ExpectedEpoch: epoch, Orders: orders,
	})
}

func MovePin(ctx context.Context, owner *client.Client, scope protocol.LibraryStateParams, move protocol.LibraryPinMove) error {
	return ApplyOperation(ctx, owner, protocol.MethodDesktopHistoryReorder, protocol.LibraryOrderParams{
		ServiceInstanceId: scope.ServiceInstanceId, ExpectedEpoch: scope.ExpectedEpoch,
		Orders: []protocol.LibraryPinOrder{}, RelativeOrder: &move,
	})
}

func DeleteTagEntries(ctx context.Context, owner *client.Client, params protocol.LibraryTagBatchParams) (uint64, error) {
	if params.ServiceInstanceId == "" {
		params.ServiceInstanceId = owner.Hello().State.ServiceInstanceId
	}
	return deleteEntries(ctx, owner, protocol.MethodDesktopTagsDeleteEntries, params)
}

func DeleteTagWithContents(ctx context.Context, owner *client.Client, name string, epoch uint64) (uint64, error) {
	return deleteEntries(ctx, owner, protocol.MethodDesktopTagsDeleteContents, protocol.LibraryTagParams{
		ServiceInstanceId: owner.Hello().State.ServiceInstanceId, ExpectedEpoch: epoch, Name: name,
	})
}

func deleteEntries(ctx context.Context, owner *client.Client, method protocol.Method, params any) (uint64, error) {
	var result protocol.LibraryDeleted
	err := owner.DesktopCall(ctx, method, params, "LibraryDeleted", &result)
	if err == nil && result.CleanupFailed {
		err = errors.New("History was deleted, but attachment cleanup failed")
	}
	return result.DeletedCount, err
}
