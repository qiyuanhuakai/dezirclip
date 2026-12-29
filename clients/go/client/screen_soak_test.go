package client

import (
	"bytes"
	"context"
	"image"
	"image/png"
	"os"
	"runtime"
	"runtime/metrics"
	"sync"
	"testing"
	"time"
)

// Opt in with DZC_SCREEN_SOAK=1, -count=1 -timeout=15m. Use an otherwise
// idle process so we can observe ordinary idle GC and scavenging. Includes
// both ends of the in-memory transport and the synthetic PNG source.
func TestScreenIdleRecovery(t *testing.T) {
	if os.Getenv("DZC_SCREEN_SOAK") != "1" {
		t.Skip("long, opt-in idle and concurrent PNG measurement")
	}
	const width = 1280
	sample := func() []byte {
		img := image.NewNRGBA(image.Rect(0, 0, width, 1024))
		for i := range img.Pix {
			img.Pix[i] = byte((i >> 6) ^ i)
		}
		var buf bytes.Buffer
		if err := (&png.Encoder{CompressionLevel: png.NoCompression}).Encode(&buf, img); err != nil {
			t.Fatal(err)
		}
		return buf.Bytes()
	}()
	measure := func(round int, stage string, peak uint64) {
		var m runtime.MemStats
		runtime.ReadMemStats(&m)
		s := []metrics.Sample{{Name: "/gc/heap/live:bytes"}}
		metrics.Read(s)
		t.Logf("round=%d stage=%s total_alloc=%d heap=%d last_gc_live=%d sampled_peak=%d mapped_unreleased=%d goroutines=%d collections=%d",
			round, stage, m.TotalAlloc, m.HeapAlloc, s[0].Value.Uint64(), peak, m.Sys-m.HeapReleased, runtime.NumGoroutine(), m.NumGC)
	}
	copyPair := func() {
		var group sync.WaitGroup
		for i := 0; i < 2; i++ {
			group.Go(func() {
				out, err := transferScreen(t.Context(), sample, -1, width)
				if err != nil || !bytes.Equal(out, sample) {
					t.Errorf("transfer mismatch: %v", err)
				}
			})
		}
		group.Wait()
	}
	copyPair()
	measure(0, "warm", 0)
	for round := 1; round <= 3; round++ {
		done := make(chan struct{})
		peaks := make(chan uint64, 1)
		go func() {
			var maxHeap uint64
			tick := time.NewTicker(5 * time.Millisecond)
			defer tick.Stop()
			for {
				select {
				case <-done:
					peaks <- maxHeap
					return
				case <-tick.C:
					var m runtime.MemStats
					runtime.ReadMemStats(&m)
					maxHeap = max(maxHeap, m.HeapAlloc)
				}
			}
		}()
		for range 4 {
			copyPair()
			ctx, cancel := context.WithCancel(t.Context())
			cancel()
			if out, err := transferScreen(ctx, sample, -1, width); out != nil || err == nil {
				t.Error("cancelled transfer returned data")
			}
			if out, err := transferScreen(t.Context(), sample, 192<<10, width); out != nil || err == nil {
				t.Error("broken connection returned partial data")
			}
		}
		close(done)
		measure(round, "closed", <-peaks)
		time.Sleep(135 * time.Second)
		measure(round, "idle", 0)
	}
	runtime.KeepAlive(sample)
}
