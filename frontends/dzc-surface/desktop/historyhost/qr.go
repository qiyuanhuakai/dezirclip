package historyhost

import (
	"context"
	"errors"

	"github.com/qiyuanhuakai/dezirclip/clients/go/client"
	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/qrpreview"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/internal/desktop/application"
)

// NewQRReader borrows the authenticated connection used for entry snapshots.
func NewQRReader(owner *client.Client) func(context.Context, protocol.DesktopEntryParams) (protocol.DesktopQrPreview, error) {
	return application.NewLibraryReader(owner, nil).HistoryQR
}

func QRResult(err error) error {
	var remote *client.RemoteError
	if errors.As(err, &remote) && remote.Code == protocol.WireErrorCodeHistoryRevisionChanged {
		return qrpreview.ErrChanged
	}
	return err
}
