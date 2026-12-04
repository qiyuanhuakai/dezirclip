package performance

import (
	"fmt"
	"runtime"
	"strings"
	"testing"

	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/history"
)

// BenchmarkNativeHistorySnapshot measures the detached rows the Native main
// view asks for as it draws a viewport over an already loaded history.
func BenchmarkNativeHistorySnapshot(b *testing.B) {
	const visible = 16
	for _, loaded := range []int{40, 400, 4000} {
		b.Run(fmt.Sprintf("loaded_%d", loaded), func(b *testing.B) {
			state := protocol.RuntimeState{ServiceInstanceId: "benchmark", PrivacyEpoch: 1, HistoryRevision: 1}
			var controller history.Controller
			controller.Reset(state, history.Filter{})
			text := strings.Repeat("synthetic clipboard text\n", 15)
			html, ocr, status := "<p>"+text+"</p>", text, "complete"
			for start := 0; start < loaded; start += history.PageSize {
				rows := make([]protocol.DesktopEntry, history.PageSize)
				for i := range rows {
					rows[i] = protocol.DesktopEntry{
						Id: int64(start + i + 1), Content: text, ContentType: "text",
						Tags:         []string{"alpha", "beta", "gamma"},
						ContentKinds: []string{"text", "rich_text"},
						HtmlContent:  &html, OcrText: &ocr, OcrStatus: &status,
					}
				}
				page := history.Page{State: state, Rows: rows, More: start+len(rows) < loaded, Total: uint64(loaded)}
				if !controller.Apply(controller.Request(), page) {
					b.Fatal("fixture did not accept its next page")
				}
			}
			if controller.Count() != loaded {
				b.Fatalf("wanted %d loaded rows, got %d", loaded, controller.Count())
			}
			first := loaded/2 - visible/2
			var snapshot [visible]protocol.DesktopEntry
			b.ReportAllocs()
			for b.Loop() {
				for i := range snapshot {
					snapshot[i] = controller.Row(first + i)
				}
			}
			runtime.KeepAlive(snapshot)
		})
	}
}
