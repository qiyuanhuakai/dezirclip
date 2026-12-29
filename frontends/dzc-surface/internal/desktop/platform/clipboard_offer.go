package platform

import (
	"github.com/MoeForge/moego/base64"

	"github.com/egoist/mygo/transfer"
	"github.com/qiyuanhuakai/dezirclip/clients/go/client"
	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
)

// DecodeClipboardOffer converts the Host's MIME payload to clipboard data without changing its formats.
func DecodeClipboardOffer(offer protocol.ClipboardOffer) (transfer.Data, error) {
	representations := make([]transfer.Representation, 0, len(offer.Representations))
	for _, item := range offer.Representations {
		bytes, err := base64.StdEncoding.DecodeString(item.DataBase64)
		if err != nil {
			return transfer.Data{}, client.ErrProtocol
		}
		representations = append(representations, transfer.Bytes(transfer.Format(item.Mime), bytes))
	}
	return transfer.New(transfer.NewItem(representations...)), nil
}
