// Package filetransfer coordinates desktop file writes without a window toolkit.
package filetransfer

import (
	"context"
	"errors"
	"time"

	"github.com/qiyuanhuakai/dezirclip/clients/go/client"
	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
)

type DropRequest struct {
	params protocol.FileDropParams
}

func PrepareDrop(state protocol.RuntimeState, paths []string) (DropRequest, bool) {
	if state.ServiceInstanceId == "" || len(paths) == 0 || len(paths) > 256 {
		return DropRequest{}, false
	}
	seen := make(map[string]struct{}, len(paths))
	files := make([]string, 0, len(paths))
	for _, path := range paths {
		if _, exists := seen[path]; !exists {
			seen[path] = struct{}{}
			files = append(files, path)
		}
	}
	return DropRequest{protocol.FileDropParams{
		Paths: files, ServiceInstanceId: state.ServiceInstanceId, ExpectedEpoch: state.PrivacyEpoch,
	}}, true
}

func (r DropRequest) Current(state protocol.RuntimeState) bool {
	return r.params.ServiceInstanceId == state.ServiceInstanceId && r.params.ExpectedEpoch == state.PrivacyEpoch
}

func (r DropRequest) Run(parent context.Context, write DropWriter) (bool, error) {
	ctx, cancel := context.WithTimeout(parent, 4*time.Second)
	defer cancel()
	if err := ctx.Err(); err != nil {
		return false, err
	}
	return write(ctx, r.params)
}

type DropWriter func(context.Context, protocol.FileDropParams) (savedToHistory bool, err error)

func DispatchDrop(
	ctx context.Context, params protocol.FileDropParams, canImport, ownDrag bool,
	drop, importFiles func(context.Context, protocol.FileDropParams) error,
) (bool, error) {
	if ownDrag {
		return false, nil
	}
	err := drop(ctx, params)
	var remote *client.RemoteError
	if canImport && errors.As(err, &remote) && remote.Code == protocol.WireErrorCodeUnsupportedCapability {
		if err = ctx.Err(); err != nil {
			return false, err
		}
		err = importFiles(ctx, params)
		return err == nil, err
	}
	return false, err
}
