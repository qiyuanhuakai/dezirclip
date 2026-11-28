package application

import (
	"context"

	"github.com/qiyuanhuakai/dezirclip/clients/go/client"
	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
)

func ToolCatalog(ctx context.Context, owner *client.Client) (protocol.ToolCatalog, error) {
	var catalog protocol.ToolCatalog
	err := owner.DesktopCall(ctx, protocol.MethodDesktopToolsCatalog, protocol.ToolCatalogParams{}, "ToolCatalog", &catalog)
	return catalog, err
}

func Classify(ctx context.Context, owner *client.Client, text string) ([]string, error) {
	var result protocol.ToolClassification
	err := owner.DesktopCall(ctx, protocol.MethodDesktopToolsClassify, protocol.ToolClassifyParams{Text: text}, "ToolClassification", &result)
	return result.Kinds, err
}

func Transform(ctx context.Context, owner *client.Client, params protocol.ToolTransformParams) (string, error) {
	var result protocol.ToolText
	err := owner.DesktopCall(ctx, protocol.MethodDesktopToolsTransform, params, "ToolText", &result)
	return result.Text, err
}

func CopyTransformed(ctx context.Context, owner *client.Client, params protocol.DesktopTransformCopyParams) error {
	var result protocol.OperationResult
	err := owner.DesktopCall(ctx, protocol.MethodDesktopClipboardTransformCopy, params, "OperationResult", &result)
	if err == nil && !result.Performed {
		return client.ErrProtocol
	}
	return err
}

func QR(ctx context.Context, owner *client.Client, params protocol.ToolQrParams) (string, error) {
	var result protocol.ToolText
	err := owner.DesktopCall(ctx, protocol.MethodDesktopToolsQr, params, "ToolText", &result)
	return result.Text, err
}

func (r LibraryReader) HistoryQR(ctx context.Context, params protocol.DesktopEntryParams) (protocol.DesktopQrPreview, error) {
	var preview protocol.DesktopQrPreview
	_, err := r.ReadSnapshot(ctx, protocol.MethodDesktopHistoryQr, params, "DesktopQrPreview", &preview, params.ExpectedEpoch)
	return preview, err
}

func CopyHistoryQR(ctx context.Context, owner *client.Client, params protocol.DesktopQrCopyParams) error {
	var result protocol.OperationResult
	err := owner.DesktopCall(ctx, protocol.MethodDesktopClipboardQrCopy, params, "OperationResult", &result)
	if err == nil && !result.Performed {
		return client.ErrProtocol
	}
	return err
}

func OcrEngine(ctx context.Context, owner *client.Client) (protocol.OcrEngineInfo, error) {
	var result protocol.OcrEngineInfo
	err := owner.DesktopCall(ctx, protocol.MethodDesktopOcrEngine, protocol.ToolCatalogParams{}, "OcrEngineInfo", &result)
	return result, err
}

func (r LibraryReader) OcrText(ctx context.Context, recognize bool, params protocol.ManualOcrParams) (protocol.ManualOcrText, error) {
	var result protocol.ManualOcrText
	instance := r.owner.Hello().State.ServiceInstanceId
	method := protocol.MethodDesktopOcrStatus
	if recognize {
		if params.ServiceInstanceId != instance {
			return result, client.ErrProtocol
		}
		method = protocol.MethodDesktopOcrRecognize
	} else {
		if params.ServiceInstanceId != "" && params.ServiceInstanceId != instance {
			return result, client.ErrProtocol
		}
		params.Reveal = false
		params.ServiceInstanceId = instance
	}
	_, err := r.ReadSnapshot(ctx, method, params, "ManualOcrText", &result, params.ExpectedEpoch)
	return result, err
}

func CopyOCRText(ctx context.Context, owner *client.Client, params protocol.ManualOcrParams) error {
	var result protocol.OperationResult
	err := owner.DesktopCall(ctx, protocol.MethodDesktopClipboardOcrCopy, params, "OperationResult", &result)
	if err == nil && !result.Performed {
		return client.ErrProtocol
	}
	return err
}

func (r LibraryReader) RecognizeOCRWithoutText(ctx context.Context, params protocol.ManualOcrParams) error {
	var result protocol.ManualOcrText
	var noText uint32
	params.MaxTextBytes = &noText
	_, err := r.ReadSnapshotOnce(ctx, protocol.MethodDesktopOcrRecognize, params, "ManualOcrText", &result, params.ExpectedEpoch)
	return err
}

func (r LibraryReader) OCRPreview(ctx context.Context, params protocol.ManualOcrParams) (protocol.ManualOcrText, error) {
	var result protocol.ManualOcrText
	maximum := uint32(16 * 1024)
	params.MaxTextBytes = &maximum
	_, err := r.ReadSnapshot(ctx, protocol.MethodDesktopOcrStatus, params, "ManualOcrText", &result, params.ExpectedEpoch)
	return result, err
}
