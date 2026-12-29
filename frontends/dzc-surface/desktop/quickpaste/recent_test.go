package quickpaste

import (
	"context"
	"testing"
	"time"

	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
)

func TestCategoryFilterPreservesInputAndRevokesLatePage(t *testing.T) {
	m := ready(t)
	m.Edit("alpha", false)
	old := m.Begin(0)
	if !m.Filter("image") || m.Apply(old, protocol.SurfacePage{State: state()}) || m.CanSelect() {
		t.Fatal("a filter must invalidate the previous page")
	}
	request := make(chan protocol.SurfacePageParams, 1)
	published := make(chan func(), 1)
	if !m.Query(0, func(ctx context.Context, params protocol.SurfacePageParams) (protocol.SurfacePage, error) {
		request <- params
		<-ctx.Done()
		return protocol.SurfacePage{State: state()}, nil
	}, func(fn func()) { published <- fn }, "failed", func(ReadOutcome) { t.Fatal("stale filter published") }) {
		t.Fatal("filtered query did not start")
	}
	select {
	case params := <-request:
		if params.Kind == nil || *params.Kind != "image" || params.Query == nil || *params.Query != "alpha" || params.Mode == nil || *params.Mode != protocol.SearchModeFuzzy {
			t.Fatal("lost category or fuzzy query")
		}
	case <-time.After(time.Second):
		t.Fatal("filtered query timed out")
	}
	m.Filter("")
	select {
	case fn := <-published:
		fn()
	case <-time.After(time.Second):
		t.Fatal("filter change did not cancel read")
	}
	m.Edit("ni", true)
	m.Filter("file")
	if !m.Composing || m.RawQuery != "ni" || m.Query(0, nil, nil, "", nil) {
		t.Fatal("filter committed the IME preedit")
	}
	m.Clear()
	if m.Kind != "" || m.Filter("text") {
		t.Fatal("filter survived dismissal")
	}
}

func TestRingRecentCategoryBeyondFirstMixedPage(t *testing.T) {
	var calls []string
	read := func(_ context.Context, req protocol.SurfacePageParams) (protocol.SurfacePage, error) {
		kind := ""
		if req.Kind != nil {
			kind = *req.Kind
		}
		calls = append(calls, kind)
		page := protocol.SurfacePage{State: state()}
		for id := int64(150); id >= 1; id-- {
			e := row(id)
			e.Timestamp = id
			if id == 150 || id%10 == 1 {
				e.Kind = "image"
			}
			if kind != "" && e.Kind != kind {
				continue
			}
			if len(page.Entries) == PageSize {
				offset := uint32(PageSize)
				page.HasMore, page.NextOffset = true, &offset
				break
			}
			page.Entries = append(page.Entries, e)
		}
		return page, nil
	}
	req := Ticket{State: state()}.params()
	page, err := RecentRingReader(read, false)(context.Background(), req)
	if err != nil || len(calls) != 2 || calls[0] != "" || calls[1] != "image" || page.HasMore || page.NextOffset != nil || len(page.Entries) != RingCapacity {
		t.Fatalf("sparse category not filled: %v, calls %v, count %d", err, calls, len(page.Entries))
	}
	for i, e := range page.Entries {
		if e.Kind != "image" || i > 0 && e.Timestamp >= page.Entries[i-1].Timestamp {
			t.Fatal("wrong type, duplicate or wrong order")
		}
	}
}

func TestRingPinsAliasesAndInvalidPaging(t *testing.T) {
	req := Ticket{State: state()}.params()
	read := func(_ context.Context, q protocol.SurfacePageParams) (protocol.SurfacePage, error) {
		page := protocol.SurfacePage{State: state()}
		if q.Kind != nil && *q.Kind == "link" {
			e := row(200)
			e.Kind, e.Timestamp = "link", 200
			page.Entries = []protocol.EntrySummary{e}
			return page, nil
		}
		if q.Offset == 0 {
			for i := range PageSize {
				e := row(int64(i + 1))
				e.Kind, e.Pinned, e.Timestamp = "url", true, int64(i+1)
				page.Entries = append(page.Entries, e)
			}
			offset := uint32(PageSize)
			page.HasMore, page.NextOffset = true, &offset
		} else {
			e := row(100)
			e.Kind, e.Timestamp = "url", 100
			page.Entries = []protocol.EntrySummary{e}
		}
		return page, nil
	}
	page, err := RecentRingReader(read, true)(context.Background(), req)
	if err != nil || len(page.Entries) != RingCapacity || page.Entries[0].Id != 100 || page.Entries[1].Id != 50 {
		t.Fatal("pinned order displaced recent content")
	}
	kind := "url"
	req.Kind = &kind
	page, err = RecentRingReader(read, false)(context.Background(), req)
	if err != nil || len(page.Entries) != RingCapacity || page.Entries[0].Id != 200 || page.Entries[1].Id != 100 {
		t.Fatal("alias pages were not merged by recency")
	}
	for _, bad := range []protocol.SurfacePage{
		{State: state(), HasMore: true, Entries: []protocol.EntrySummary{row(2)}},
		{State: protocol.RuntimeState{}, Entries: []protocol.EntrySummary{row(2)}},
	} {
		_, err = RecentRingReader(func(context.Context, protocol.SurfacePageParams) (protocol.SurfacePage, error) { return bad, nil }, true)(context.Background(), req)
		if err == nil {
			t.Fatal("accepted an invalid or stale page")
		}
	}
}
