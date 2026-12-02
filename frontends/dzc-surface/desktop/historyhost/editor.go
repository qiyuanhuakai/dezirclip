package historyhost

import (
	"context"
	"errors"

	"github.com/qiyuanhuakai/dezirclip/clients/go/client"
	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/entryedit"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/internal/desktop/application"
)

// NewEditor uses an authenticated desktop client without owning its connection.
func NewEditor(owner *client.Client) entryedit.Ports {
	return BindEditor(application.NewLibraryReader(owner, nil))
}

// BindEditor adapts the existing authenticated entry and manual upload paths.
func BindEditor(reader application.LibraryReader) entryedit.Ports {
	return entryedit.Ports{
		Read: func(ctx context.Context, target protocol.DesktopEntryParams, stamp int64, kind string) (entryedit.Loaded, error) {
			text, edit, err := reader.LoadEntryEdit(ctx, target, stamp, kind)
			if errors.Is(err, application.ErrEntryTextTooLarge) {
				err = entryedit.ErrTooLarge
			}
			if err != nil {
				return entryedit.Loaded{}, err
			}
			return entryedit.Loaded{Text: text, Write: func(ctx context.Context, text string, confirmed bool) error {
				err := reader.SaveEntryEdit(ctx, edit, text, confirmed)
				var remote *client.RemoteError
				if errors.As(err, &remote) && remote.Code == protocol.WireErrorCodeHistoryRevisionChanged {
					return entryedit.ErrConflict
				}
				return err
			}}, nil
		},
		Add:  reader.AddEntryText,
		Fits: application.EntryTextFits,
	}
}
