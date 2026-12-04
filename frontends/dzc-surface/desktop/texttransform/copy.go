// Package texttransform coordinates copying transformed history text.
package texttransform

import (
	"context"
	"errors"
	"time"

	"github.com/qiyuanhuakai/dezirclip/clients/go/client"
	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
)

func TextEntry(kind string) bool {
	switch kind {
	case "", "image", "video", "file", "files":
		return false
	default:
		return true
	}
}

type CopyRequest struct {
	params     protocol.DesktopTransformCopyParams
	generation uint64
}

func PrepareCopy(state protocol.RuntimeState, row protocol.DesktopEntry, generation uint64, kind string, reveal bool) (CopyRequest, bool) {
	if state.ServiceInstanceId == "" || !TextEntry(row.ContentType) {
		return CopyRequest{}, false
	}
	return CopyRequest{
		params: protocol.DesktopTransformCopyParams{
			Id: row.Id, ServiceInstanceId: state.ServiceInstanceId, ExpectedEpoch: state.PrivacyEpoch,
			Kind: kind, Reveal: reveal,
		},
		generation: generation,
	}, true
}

func (r CopyRequest) Current(state protocol.RuntimeState, generation uint64) bool {
	return r.params.ServiceInstanceId == state.ServiceInstanceId && r.params.ExpectedEpoch == state.PrivacyEpoch &&
		r.generation == generation
}

type CopyPorts struct {
	Write           func(context.Context, protocol.DesktopTransformCopyParams) error
	ForegroundOffer func(context.Context, protocol.DesktopTransformCopyParams) error
}

func (r CopyRequest) Run(lifetime context.Context, ports CopyPorts) error {
	ctx, cancel := context.WithTimeout(lifetime, 5*time.Second)
	defer cancel()
	if err := ctx.Err(); err != nil {
		return err
	}
	err := ports.Write(ctx, r.params)
	var remote *client.RemoteError
	if ports.ForegroundOffer == nil || !errors.As(err, &remote) || remote.Code != protocol.WireErrorCodeUnsupportedCapability {
		return err
	}
	if cancelled := ctx.Err(); cancelled != nil {
		return cancelled
	}
	return ports.ForegroundOffer(ctx, r.params)
}
