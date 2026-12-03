package application

import (
	"context"
	"path/filepath"
	"slices"
	"strings"

	"github.com/qiyuanhuakai/dezirclip/clients/go/client"
	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
)

func PreviewBackup(ctx context.Context, owner *client.Client, epoch uint64, path string) ([]protocol.BackupPreviewRow, error) {
	return previewBackup(ctx, owner, protocol.BackupPreviewParams{
		ServiceInstanceId: owner.Hello().State.ServiceInstanceId, ExpectedEpoch: epoch, Path: path,
	})
}

func previewBackup(ctx context.Context, owner *client.Client, params protocol.BackupPreviewParams) ([]protocol.BackupPreviewRow, error) {
	var result protocol.BackupPreview
	err := owner.DesktopCall(ctx, protocol.MethodDesktopBackupPreview, params, "BackupPreview", &result)
	return result.Entries, err
}

func InspectBackup(ctx context.Context, owner *client.Client, params protocol.BackupPreviewParams) (protocol.BackupInspection, error) {
	var result protocol.BackupInspection
	var capabilities protocol.CapabilityReport
	if err := owner.DesktopCall(ctx, protocol.MethodCapabilities, struct{}{}, "CapabilityReport", &capabilities); err != nil {
		return result, err
	}
	if slices.Contains(capabilities.Methods, string(protocol.MethodDesktopBackupInspectSource)) {
		err := owner.DesktopCall(ctx, protocol.MethodDesktopBackupInspectSource, params, "BackupInspection", &result)
		return result, err
	}
	if !slices.Contains(capabilities.Methods, string(protocol.MethodDesktopBackupInspect)) {
		switch strings.ToLower(filepath.Ext(params.Path)) {
		case ".dzc", ".tiez":
			return protocol.BackupInspection{Encrypted: true, Entries: []protocol.BackupPreviewRow{}}, nil
		}
		var err error
		result.Entries, err = previewBackup(ctx, owner, params)
		return result, err
	}
	err := owner.DesktopCall(ctx, protocol.MethodDesktopBackupInspect, params, "BackupInspection", &result)
	return result, err
}

func ImportBackup(ctx context.Context, owner *client.Client, params protocol.BackupImportParams) (protocol.BackupImportResult, error) {
	var result protocol.BackupImportResult
	if params.Mode == "replace" && params.ExpectedSourceSha256 == nil {
		return result, client.ErrProtocol
	}
	err := owner.DesktopCall(ctx, protocol.MethodDesktopBackupImport, params, "BackupImportResult", &result)
	return result, err
}

func ExportBackup(ctx context.Context, owner *client.Client, epoch uint64, path, format string, passphrase *string) (protocol.BackupExportResult, error) {
	params := protocol.BackupExportParams{ServiceInstanceId: owner.Hello().State.ServiceInstanceId, ExpectedEpoch: epoch, Path: path, Format: format, Passphrase: passphrase}
	return ExportBackupOwned(ctx, owner, params)
}

func ExportBackupOwned(ctx context.Context, owner *client.Client, params protocol.BackupExportParams) (protocol.BackupExportResult, error) {
	var result protocol.BackupExportResult
	err := owner.DesktopCall(ctx, protocol.MethodDesktopBackupExport, params, "BackupExportResult", &result)
	return result, err
}
