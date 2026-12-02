package main

import (
	"context"
	"encoding/json"

	"github.com/qiyuanhuakai/dezirclip/clients/go/client"
	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/internal/desktop/application"
)

func (*DesktopShell) PackageTool(ctx context.Context, action string) (json.RawMessage, error) {
	return client.PackageTool(ctx, action)
}

func (l *Library) Background(ctx context.Context, epoch uint64, expected string) (*string, error) {
	return l.reader().Background(ctx, epoch, expected)
}

// Reauthorize a background already held by this WebView without transferring its pixels again.
func (l *Library) BackgroundSelected(ctx context.Context, epoch uint64, expected string) (bool, error) {
	return l.reader().BackgroundSelected(ctx, epoch, expected)
}

func (l *Library) PreviewBackup(ctx context.Context, epoch uint64, path string) ([]protocol.BackupPreviewRow, error) {
	return application.PreviewBackup(ctx, l.owner, epoch, path)
}

func (l *Library) InspectBackup(ctx context.Context, epoch uint64, path string) (protocol.BackupInspection, error) {
	return application.InspectBackup(ctx, l.owner, epoch, path)
}

func (l *Library) ImportBackup(ctx context.Context, epoch uint64, path, mode string, passphrase *string) (protocol.BackupImportResult, error) {
	return application.ImportBackup(ctx, l.owner, epoch, path, mode, passphrase)
}

func (l *Library) ExportBackup(ctx context.Context, epoch uint64, path, format string, passphrase *string) (protocol.BackupExportResult, error) {
	return application.ExportBackup(ctx, l.owner, epoch, path, format, passphrase)
}

func (l *Library) ToolCatalog(ctx context.Context) (protocol.ToolCatalog, error) {
	return application.ToolCatalog(ctx, l.owner)
}

func (l *Library) SystemFonts(ctx context.Context) ([]protocol.DesktopFont, error) {
	return application.SystemFonts(ctx, l.owner)
}

func (l *Library) EmojiFavorites(ctx context.Context, epoch uint64, path *string) (protocol.EmojiFavoritesResult, error) {
	return application.EmojiFavorites(ctx, l.owner, epoch, path)
}

func (l *Library) MutateFavorite(ctx context.Context, epoch uint64, action, path string) (string, error) {
	return application.MutateFavorite(ctx, l.owner, epoch, action, path)
}

func (l *Library) ImportFavoriteData(ctx context.Context, epoch uint64, dataURL string) (string, error) {
	return application.ImportFavoriteData(ctx, l.owner, epoch, dataURL)
}

func (l *Library) Classify(ctx context.Context, text string) ([]string, error) {
	return application.Classify(ctx, l.owner, text)
}

func (l *Library) Transform(ctx context.Context, params protocol.ToolTransformParams) (string, error) {
	return application.Transform(ctx, l.owner, params)
}

func (l *Library) CopyTransformed(ctx context.Context, params protocol.DesktopTransformCopyParams) error {
	return application.CopyTransformed(ctx, l.owner, params)
}

func (l *Library) QR(ctx context.Context, params protocol.ToolQrParams) (string, error) {
	return application.QR(ctx, l.owner, params)
}

func (l *Library) HistoryQR(ctx context.Context, params protocol.DesktopEntryParams) (protocol.DesktopQrPreview, error) {
	return l.reader().HistoryQR(ctx, params)
}

func (l *Library) CopyHistoryQR(ctx context.Context, params protocol.DesktopQrCopyParams) error {
	return application.CopyHistoryQR(ctx, l.owner, params)
}

func (l *Library) OcrEngine(ctx context.Context) (protocol.OcrEngineInfo, error) {
	return application.OcrEngine(ctx, l.owner)
}

func (l *Library) OcrText(ctx context.Context, recognize bool, params protocol.ManualOcrParams) (protocol.ManualOcrText, error) {
	return l.reader().OcrText(ctx, recognize, params)
}

func (l *Library) copyOCRText(ctx context.Context, params protocol.ManualOcrParams) error {
	return application.CopyOCRText(ctx, l.owner, params)
}

func (l *Library) recognizeForNative(ctx context.Context, params protocol.ManualOcrParams) error {
	return l.reader().RecognizeOCRWithoutText(ctx, params)
}

func (l *Library) nativeOCRPreview(ctx context.Context, params protocol.ManualOcrParams) (protocol.ManualOcrText, error) {
	return l.reader().OCRPreview(ctx, params)
}
