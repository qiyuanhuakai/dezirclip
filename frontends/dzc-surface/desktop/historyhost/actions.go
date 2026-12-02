package historyhost

import (
	"context"

	"github.com/qiyuanhuakai/dezirclip/clients/go/client"
	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/history"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/internal/desktop/application"
)

// Entries borrows the authenticated desktop client. Clipboard writes are
// copy-only here; the native window runtime supplies its own paste target.
type Entries struct {
	owner *client.Client
}

func NewEntries(owner *client.Client) Entries {
	return Entries{owner: owner}
}

func (e Entries) State(ctx context.Context) (protocol.RuntimeState, error) {
	status, err := application.PrivacyStatus(ctx, e.owner, nil)
	return status.State, err
}

func (e Entries) Verify(ctx context.Context, expected protocol.LibraryStateParams) error {
	state, err := e.State(ctx)
	if err != nil {
		return err
	}
	if state.ServiceInstanceId != expected.ServiceInstanceId || state.PrivacyEpoch != expected.ExpectedEpoch {
		return history.ErrActionSuperseded
	}
	return nil
}

func (e Entries) Copy(ctx context.Context, params protocol.DesktopCopyParams) (string, error) {
	if params.Paste || params.Id == 0 || params.ServiceInstanceId != e.owner.Hello().State.ServiceInstanceId {
		return "", client.ErrProtocol
	}
	var result protocol.OperationResult
	err := e.owner.DesktopCall(ctx, protocol.MethodDesktopClipboardCopy, params, "OperationResult", &result)
	if err != nil {
		return "", err
	}
	if !result.Performed {
		return "", client.ErrProtocol
	}
	return "completed", nil
}

func (e Entries) Ports() history.ActionPorts {
	return history.ActionPorts{
		Copy: e.Copy,
		Open: func(ctx context.Context, params protocol.ExternalOpenParams) error {
			return application.OpenEntry(ctx, e.owner, params)
		},
		Share: func(ctx context.Context, params protocol.ShareEntryParams) (bool, error) {
			return application.ShareEntry(ctx, e.owner, params)
		},
		Mutate: func(ctx context.Context, params protocol.DesktopMutationParams) (int64, error) {
			return application.MutateEntry(ctx, e.owner, params)
		},
	}
}
