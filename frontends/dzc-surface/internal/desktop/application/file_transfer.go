package application

import (
	"context"
	"errors"

	"github.com/qiyuanhuakai/dezirclip/clients/go/client"
	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
)

func DropFiles(ctx context.Context, owner *client.Client, params protocol.FileDropParams) error {
	var result protocol.OperationResult
	if err := owner.DesktopCall(ctx, protocol.MethodDesktopFilesDrop, params, "OperationResult", &result); err != nil {
		return err
	}
	if !result.Performed {
		return errors.New("FileDropUnconfirmed")
	}
	return nil
}

func ImportDroppedFiles(ctx context.Context, owner *client.Client, params protocol.FileDropParams) error {
	return ApplyOperation(ctx, owner, protocol.MethodDesktopFilesImport, params)
}

func DragFilePaths(ctx context.Context, owner *client.Client, params protocol.FileDragParams) ([]string, error) {
	var files protocol.FileDragResult
	err := owner.DesktopCall(ctx, protocol.MethodDesktopFilesDrag, params, "FileDragResult", &files)
	return files.Paths, err
}
