// Package historyhost adapts authenticated desktop snapshots to the history model.
package historyhost

import (
	"context"

	"github.com/qiyuanhuakai/dezirclip/clients/go/client"
	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/history"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/internal/desktop/application"
)

// PageSource supplies the existing desktop snapshot capabilities. The reader
// borrows the source; it does not open or close a window's event connection.
type PageSource interface {
	HistoryPage(context.Context, protocol.DesktopPageParams, protocol.RuntimeState) ([]protocol.DesktopEntry, protocol.RuntimeState, error)
	TagPage(context.Context, protocol.DesktopTagPageParams) (protocol.DesktopTagItemsPage, protocol.RuntimeState, error)
}

// NewReader builds a page reader from an already authenticated desktop client.
// A caller that uses the client for other work remains responsible for it.
func NewReader(owner *client.Client) history.ReadPage {
	return BindReader(application.NewLibraryReader(owner, nil))
}

// BindReader also accepts the application's instrumented snapshot reader.
func BindReader(source PageSource) history.ReadPage {
	return func(ctx context.Context, request history.Request) (history.Page, error) {
		return readPage(ctx, source, request)
	}
}

func readPage(ctx context.Context, source PageSource, request history.Request) (history.Page, error) {
	filter := request.Filter()
	if filter.Tag != "" {
		return readTagPage(ctx, source, request)
	}
	params := protocol.DesktopPageParams{Offset: request.Offset(), Limit: history.PageSize + 1}
	if filter.Query != "" {
		params.Query = &filter.Query
	}
	if filter.Kind != "" {
		params.Kind = &filter.Kind
	}
	entries, state, err := source.HistoryPage(ctx, params, request.State())
	if err != nil {
		return history.Page{}, err
	}
	return history.Page{State: state, Rows: entries[:min(history.PageSize, len(entries))], More: len(entries) > history.PageSize}, nil
}

func readTagPage(ctx context.Context, source PageSource, request history.Request) (history.Page, error) {
	filter, state := request.Filter(), request.State()
	params := protocol.DesktopTagPageParams{
		Tag: filter.Tag, Query: filter.Query, SortBy: filter.Sort, Limit: history.PageSize,
		Offset: request.Offset(), ServiceInstanceId: state.ServiceInstanceId, ExpectedEpoch: state.PrivacyEpoch,
	}
	if filter.Kind != "" {
		params.Kind = &filter.Kind
	}
	page, state, err := source.TagPage(ctx, params)
	if err != nil {
		return history.Page{}, err
	}
	return history.Page{State: state, Rows: page.Items, More: page.HasMore, Total: page.Total}, nil
}
