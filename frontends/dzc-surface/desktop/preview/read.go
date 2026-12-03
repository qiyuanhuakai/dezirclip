package preview

import (
	"context"

	"github.com/qiyuanhuakai/dezirclip/clients/go/client"
	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
)

type SnapshotHost interface {
	Call(context.Context, protocol.Method, any, string, any) error
	ReadSnapshot(context.Context, protocol.BodySnapshot, string, any) error
}

func matchesRequest(state protocol.RuntimeState, params protocol.DesktopEntryParams) bool {
	return state.ServiceInstanceId == params.ServiceInstanceId && state.PrivacyEpoch == params.ExpectedEpoch
}

func ReadContent(ctx context.Context, host SnapshotHost, params protocol.DesktopEntryParams, full bool) (protocol.DesktopEntry, protocol.RuntimeState, error) {
	includeVideo, omitOCR := true, true
	params.IncludeVideoFrame = &includeVideo
	params.OmitOcrText = &omitOCR
	size := uint32(560)
	if !full {
		params.ThumbnailDimension = &size
	}
	var snapshot protocol.BodySnapshot
	if err := host.Call(ctx, protocol.MethodDesktopHistoryGet, params, "BodySnapshot", &snapshot); err != nil {
		return protocol.DesktopEntry{}, snapshot.State, err
	}
	if !matchesRequest(snapshot.State, params) {
		return protocol.DesktopEntry{}, snapshot.State, client.ErrProtocol
	}
	var row protocol.DesktopEntry
	if err := host.ReadSnapshot(ctx, snapshot, "DesktopEntry", &row); err != nil {
		return protocol.DesktopEntry{}, snapshot.State, err
	}
	if row.Id != params.Id {
		return protocol.DesktopEntry{}, snapshot.State, client.ErrProtocol
	}
	if err := ctx.Err(); err != nil {
		return protocol.DesktopEntry{}, snapshot.State, err
	}
	return row, snapshot.State, nil
}

// ReadSourceIcon returns optional presentation metadata for the same entry
// and authority. A missing or expired icon never prevents displaying the body.
func ReadSourceIcon(ctx context.Context, host SnapshotHost, params protocol.DesktopEntryParams) string {
	if params.Reveal || ctx.Err() != nil {
		return ""
	}
	params.ThumbnailDimension = nil
	params.IncludeVideoFrame = nil
	var snapshot protocol.BodySnapshot
	if host.Call(ctx, protocol.MethodDesktopHistorySourceIcon, params, "BodySnapshot", &snapshot) != nil || !matchesRequest(snapshot.State, params) {
		return ""
	}
	var icon protocol.SourceAppIcon
	if host.ReadSnapshot(ctx, snapshot, "SourceAppIcon", &icon) != nil || ctx.Err() != nil || icon.Src == nil {
		return ""
	}
	return *icon.Src
}

func VerifyCurrent(ctx context.Context, host SnapshotHost, state protocol.RuntimeState, requireRevision bool) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	var latest protocol.RuntimeState
	if err := host.Call(ctx, protocol.MethodHealth, struct{}{}, "RuntimeState", &latest); err != nil {
		return err
	}
	if latest.ServiceInstanceId != state.ServiceInstanceId || latest.PrivacyEpoch != state.PrivacyEpoch ||
		(requireRevision && latest.HistoryRevision != state.HistoryRevision) {
		return client.ErrProtocol
	}
	return ctx.Err()
}
