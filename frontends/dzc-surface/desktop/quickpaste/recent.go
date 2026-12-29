package quickpaste

import (
	"cmp"
	"context"
	"errors"
	"slices"

	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
)

// Read enough for either geometry so undocking never leaves a short ring.
const RingCapacity = 12

var Categories = []string{"text", "image", "file", "url", "code", "video", "rich_text"}

func Category(kind string) string {
	switch kind {
	case "files":
		return "file"
	case "link":
		return "url"
	}
	return kind
}

// The Host orders pins first, then the remainder by recency. Keep only
// the newest candidates, and stop once older pages cannot displace them.
func recent(ctx context.Context, read ReadPage, req protocol.SurfacePageParams, kind string, mixed bool) (protocol.SurfacePage, error) {
	req.Offset, req.Kind = 0, nil
	if kind != "" {
		req.Kind = &kind
	}
	state := protocol.RuntimeState{ServiceInstanceId: req.ServiceInstanceId, PrivacyEpoch: req.ExpectedEpoch, HistoryRevision: req.ExpectedHistoryRevision}
	result := protocol.SurfacePage{State: state}
	for {
		if err := ctx.Err(); err != nil {
			return protocol.SurfacePage{}, err
		}
		page, err := read(ctx, req)
		if err != nil {
			return protocol.SurfacePage{}, err
		}
		if !SameIdentity(page.State, state) || page.State.EventSequence < result.State.EventSequence || len(page.Entries) > int(req.Limit) {
			return protocol.SurfacePage{}, errors.New("quick paste page changed")
		}
		result.State = page.State
		for _, entry := range page.Entries {
			if (mixed || kind != "") && (entry.PrivacyVisibility != "ordinary" || !slices.Contains(Categories, Category(entry.Kind))) {
				continue
			}
			if kind != "" && entry.Kind != kind {
				continue
			}
			result.Entries = append(result.Entries, entry)
		}
		sortRecent(result.Entries)
		// Bound retained data even if many pages consist solely of pins.
		// A truncated mixed sample may need a follow-up category query.
		limit := RingCapacity
		if mixed {
			limit = PageSize
		}
		if len(result.Entries) > limit {
			result.HasMore = true
			clear(result.Entries[limit:])
			result.Entries = result.Entries[:limit]
		}
		if !page.HasMore {
			if page.NextOffset != nil {
				return protocol.SurfacePage{}, errors.New("unexpected quick paste offset")
			}
			return result, nil
		}
		if page.NextOffset == nil || len(page.Entries) == 0 || *page.NextOffset != req.Offset+uint32(len(page.Entries)) {
			return protocol.SurfacePage{}, errors.New("invalid quick paste offset")
		}
		last := page.Entries[len(page.Entries)-1]
		if !last.Pinned && len(result.Entries) >= RingCapacity && result.Entries[RingCapacity-1].Timestamp >= last.Timestamp {
			result.HasMore = true
			return result, nil
		}
		req.Offset = *page.NextOffset
	}
}

func sortRecent(rows []protocol.EntrySummary) {
	slices.SortStableFunc(rows, func(a, b protocol.EntrySummary) int {
		return cmp.Or(cmp.Compare(b.Timestamp, a.Timestamp), cmp.Compare(b.Id, a.Id))
	})
}

// RecentRingReader uses a typed Host query for sparse categories instead
// of scanning unrelated history. Only the selected category is fetched.
func RecentRingReader(read ReadPage, single bool) ReadPage {
	return func(ctx context.Context, req protocol.SurfacePageParams) (protocol.SurfacePage, error) {
		if single {
			page, err := recent(ctx, read, req, "", false)
			page.HasMore = false
			return page, err
		}
		kind := ""
		if req.Kind != nil {
			kind = *req.Kind
		}
		if kind == "" {
			page, err := recent(ctx, read, req, "", true)
			if err != nil || len(page.Entries) == 0 {
				return page, err
			}
			kind = Category(page.Entries[0].Kind)
			page.Entries = slices.DeleteFunc(page.Entries, func(e protocol.EntrySummary) bool { return Category(e.Kind) != kind })
			if !page.HasMore || len(page.Entries) >= RingCapacity && !page.Entries[RingCapacity-1].Pinned {
				page.HasMore = false
				page.Entries = page.Entries[:min(RingCapacity, len(page.Entries))]
				return page, nil
			}
		}
		names := []string{kind}
		switch kind {
		case "file":
			names = append(names, "files")
		case "url":
			names = append(names, "link")
		}
		var page protocol.SurfacePage
		for _, name := range names {
			batch, err := recent(ctx, read, req, name, false)
			if err != nil {
				return protocol.SurfacePage{}, err
			}
			page.State = batch.State
			page.Entries = append(page.Entries, batch.Entries...)
		}
		sortRecent(page.Entries)
		page.Entries = page.Entries[:min(RingCapacity, len(page.Entries))]
		return page, nil
	}
}
