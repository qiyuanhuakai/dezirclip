package historyhost

import (
	"context"
	"errors"

	"github.com/qiyuanhuakai/dezirclip/clients/go/client"
	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/ocr"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/internal/desktop/application"
)

// OCR borrows the authenticated connection. Recognize omits text, Preview
// reads a bounded result, and Copy sends the full result to the clipboard.
type OCR struct {
	Preview   ocr.Reader
	Recognize ocr.Writer
	Copy      ocr.Writer
}

func NewOCR(owner *client.Client) OCR {
	return BindOCR(owner, application.NewLibraryReader(owner, nil))
}

func BindOCR(owner *client.Client, reader application.LibraryReader) OCR {
	return OCR{
		Preview: reader.OCRPreview,
		Recognize: func(ctx context.Context, params protocol.ManualOcrParams) error {
			err := reader.RecognizeOCRWithoutText(ctx, params)
			var remote *client.RemoteError
			if errors.As(err, &remote) && remote.Code == protocol.WireErrorCodeUnsupportedCapability {
				return ocr.ErrUnsupported
			}
			return err
		},
		Copy: func(ctx context.Context, params protocol.ManualOcrParams) error {
			return application.CopyOCRText(ctx, owner, params)
		},
	}
}
