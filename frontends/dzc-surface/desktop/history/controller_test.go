package history

import (
	"testing"
	"testing/synctest"
	"time"

	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
)

func TestSearchCoalescesAndRejectsQueuedOldResults(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var h Controller
		h.Reset(protocol.RuntimeState{ServiceInstanceId: "fixture", PrivacyEpoch: 2}, Filter{})
		queue := make(chan func(), 5)
		var result string
		edit := func(text string) {
			if h.ChangeFilter(Filter{Query: text}, text, false, false) != FilterDebounce {
				t.Fatal("expected a debounced search")
			}
			h.DebounceSearch(func(fn func()) { queue <- fn }, func() { result = text })
		}
		edit("a")
		time.Sleep(85 * time.Millisecond)
		edit("ab")
		time.Sleep(80 * time.Millisecond)
		synctest.Wait()
		if len(queue) != 0 {
			t.Fatal("dispatched a partial word")
		}
		time.Sleep(70 * time.Millisecond)
		synctest.Wait()
		if len(queue) != 1 {
			t.Fatal("local search not ready within 150 ms")
		}
		edit("abc")
		(<-queue)()
		if result != "" {
			t.Fatal("applied a stale search")
		}
		time.Sleep(150 * time.Millisecond)
		synctest.Wait()
		(<-queue)()
		if result != "abc" {
			t.Fatal("missed latest query")
		}
		if h.ChangeFilter(Filter{Query: "composition"}, "composition", true, false) != FilterUnchanged || h.Filter().Query != "abc" {
			t.Fatal("committed preedit")
		}
		edit("hidden")
		h.Retire()
		time.Sleep(300 * time.Millisecond)
		synctest.Wait()
		if len(queue) != 0 {
			t.Fatal("search woke a hidden window")
		}
	})
}
