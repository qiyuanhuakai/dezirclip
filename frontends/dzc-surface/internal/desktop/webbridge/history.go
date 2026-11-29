package webbridge

import (
	"context"

	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/internal/desktop/application"
)

// History preserves the React bridge's flattened history results. Native
// callers consume LibraryReader directly, including its separate Host state.
type History struct {
	Reader application.LibraryReader
}

type Entry struct {
	protocol.DesktopEntry
	Instance string `json:"host_instance_id"`
}

type TagPage struct {
	Items      []Entry `json:"items"`
	Total      uint64  `json:"total"`
	HasMore    bool    `json:"has_more"`
	NextOffset *uint32 `json:"next_offset"`
}

func (h History) Page(ctx context.Context, params protocol.DesktopPageParams, expected protocol.RuntimeState) ([]Entry, error) {
	entries, state, err := h.Reader.HistoryPage(ctx, params, expected)
	if err != nil {
		return nil, err
	}
	return bridgeEntries(entries, state.ServiceInstanceId), nil
}

func (h History) TagPage(ctx context.Context, params protocol.DesktopTagPageParams) (TagPage, error) {
	page, state, err := h.Reader.TagPage(ctx, params)
	if err != nil {
		return TagPage{}, err
	}
	return TagPage{
		Items: bridgeEntries(page.Items, state.ServiceInstanceId),
		Total: page.Total, HasMore: page.HasMore, NextOffset: page.NextOffset,
	}, nil
}

func (h History) Entry(ctx context.Context, params protocol.DesktopEntryParams) (Entry, error) {
	entry, state, err := h.Reader.Entry(ctx, params)
	return Entry{DesktopEntry: entry, Instance: state.ServiceInstanceId}, err
}

func (h History) Summary(ctx context.Context, params protocol.DesktopEntryParams) (Entry, error) {
	entry, state, err := h.Reader.Summary(ctx, params)
	return Entry{DesktopEntry: entry, Instance: state.ServiceInstanceId}, err
}

func bridgeEntries(entries []protocol.DesktopEntry, instance string) []Entry {
	rows := make([]Entry, len(entries))
	for i, entry := range entries {
		rows[i] = Entry{DesktopEntry: entry, Instance: instance}
	}
	return rows
}
