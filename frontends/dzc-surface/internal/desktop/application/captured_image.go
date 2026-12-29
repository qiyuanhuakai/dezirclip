package application

import (
	"bytes"
	"context"
	"github.com/MoeForge/moego/base64"
	"github.com/MoeForge/moego/json"
	"github.com/MoeForge/moego/png"

	"github.com/qiyuanhuakai/dezirclip/clients/go/client"
	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
)

// CopyCapturedPNG gives the OS selection to the Host. Begin the short-lived
// upload only after selection but retain the authority from before selection.
// Core rechecks it at each chunk, at persistence and at clipboard delivery.
func CopyCapturedPNG(ctx context.Context, owner *client.Client, scope protocol.LibraryStateParams, data []byte) error {
	config, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil || len(data) > 16<<20 || uint64(config.Width)*uint64(config.Height) > 64<<20 {
		return client.ErrProtocol
	}
	host, err := owner.DesktopConnection(ctx)
	if err != nil {
		return err
	}
	defer host.Close()
	if host.Hello().State.ServiceInstanceId != scope.ServiceInstanceId || host.Hello().State.PrivacyEpoch != scope.ExpectedEpoch {
		return client.ErrProtocol
	}
	enabled := true
	size := uint32(len(data))
	var begin protocol.CaptureBeginResult
	params := protocol.CaptureBeginParams{ServiceInstanceId: scope.ServiceInstanceId, ExpectedEpoch: scope.ExpectedEpoch, CopyToClipboard: &enabled, PngBytes: &size}
	if err := host.Call(ctx, protocol.MethodDesktopCaptureBegin, params, "CaptureBeginResult", &begin); err != nil {
		return err
	}
	if begin.CaptureId == nil || begin.State.ServiceInstanceId != scope.ServiceInstanceId || begin.State.PrivacyEpoch != scope.ExpectedEpoch {
		return client.ErrProtocol
	}
	body, err := capturePNGBody(data, begin.PngBytes)
	if err != nil {
		return err
	}
	if err := writeCaptureBody(ctx, host, *begin.CaptureId, body); err != nil {
		return err
	}
	var result protocol.OperationResult
	finish := protocol.CaptureFinishParams{CaptureId: *begin.CaptureId, SourceApp: "DezirClip Screenshot"}
	if err := host.Call(ctx, protocol.MethodDesktopCaptureFinish, finish, "OperationResult", &result); err != nil {
		return err
	}
	if !result.Performed {
		return client.ErrProtocol
	}
	return nil
}

// Only an exact echo opts in. An older service ignores the optional request
// field and receives its original GeneratedBody without restarting the upload.
func capturePNGBody(data []byte, accepted *uint32) ([]byte, error) {
	if accepted == nil {
		return json.Marshal(protocol.GeneratedBody{Kind: "image", Text: "data:image/png;base64," + base64.StdEncoding.EncodeToString(data)})
	}
	if *accepted == 0 || int(*accepted) != len(data) {
		return nil, client.ErrProtocol
	}
	return data, nil
}
