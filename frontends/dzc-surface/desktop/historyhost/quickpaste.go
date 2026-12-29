package historyhost

import (
	"context"
	"slices"
	"strings"

	"github.com/qiyuanhuakai/dezirclip/clients/go/client"
	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/quickpaste"
)

// NewQuickPasteReader reopens a short-lived connection for each bounded page.
// Only the desktop connection may enrich missing previews with ordinary metadata.
func NewQuickPasteReader(connect func(context.Context) (*client.Client, error), desktopMetadata bool) quickpaste.ReadPage {
	return func(ctx context.Context, request protocol.SurfacePageParams) (protocol.SurfacePage, error) {
		host, err := connect(ctx)
		if err != nil {
			return protocol.SurfacePage{}, err
		}
		defer host.Close()
		page, err := host.SurfacePage(ctx, request)
		if err == nil && desktopMetadata && slices.ContainsFunc(page.Entries, needsQuickPastePreview) {
			err = enrichDesktopPage(ctx, host, request, &page)
		}
		return page, err
	}
}

func needsQuickPastePreview(row protocol.EntrySummary) bool {
	return row.PrivacyVisibility == "ordinary" && row.Preview == nil &&
		(row.Kind == "rich_text" || row.Kind == "url" || row.Kind == "link")
}

// The resident Desktop already has ordinary GUI metadata authority. Enrich
// only IDs admitted by the restricted Surface page; never reveal a hidden row.
func enrichDesktopPage(ctx context.Context, host *client.Client, request protocol.SurfacePageParams, page *protocol.SurfacePage) error {
	var snapshot protocol.BodySnapshot
	params := protocol.DesktopPageParams{Limit: request.Limit, Offset: request.Offset, Query: request.Query, Kind: request.Kind}
	if err := host.Call(ctx, protocol.MethodDesktopHistoryPage, params, "BodySnapshot", &snapshot); err != nil {
		return err
	}
	if snapshot.State.ServiceInstanceId != request.ServiceInstanceId || snapshot.State.PrivacyEpoch != request.ExpectedEpoch || snapshot.State.HistoryRevision != request.ExpectedHistoryRevision {
		return client.ErrProtocol
	}
	var metadata protocol.DesktopEntries
	if err := host.ReadSnapshot(ctx, snapshot, "DesktopEntries", &metadata); err != nil {
		return err
	}
	byID := make(map[int64]string)
	for _, entry := range metadata.Entries {
		if entry.ContentType != "rich_text" && entry.ContentType != "url" && entry.ContentType != "link" {
			continue
		}
		text := strings.TrimSpace(entry.Preview)
		lower := strings.ToLower(text)
		if strings.HasPrefix(lower, "data:") || strings.HasPrefix(lower, "file:") || strings.HasPrefix(lower, "asset:") || strings.ContainsAny(text, "<>") {
			continue
		}
		byID[entry.Id] = text
	}
	for i := range page.Entries {
		row := &page.Entries[i]
		if needsQuickPastePreview(*row) {
			if text := byID[row.Id]; text != "" {
				row.Preview = &text
			}
		}
	}
	return nil
}
