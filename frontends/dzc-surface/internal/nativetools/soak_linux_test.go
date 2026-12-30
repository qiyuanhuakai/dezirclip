package nativetools

import (
	"bytes"
	"context"
	"errors"
	"os"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// Run the test binary next to the assembled module, from the checkout root.
// The counters wrap the real allocation boundary. No forced GC or unloading
// of MyGo's process-lifetime library handle is involved.
func TestInstalledModuleSoak(t *testing.T) {
	raw := os.Getenv("DZC_NATIVE_SOAK_ROUNDS")
	if raw == "" {
		t.Skip("set DZC_NATIVE_SOAK_ROUNDS with a matching packaged module")
	}
	rounds, err := strconv.Atoi(raw)
	if err != nil || rounds < 1 || rounds > 100 {
		t.Fatal("expected 1 to 100 rounds")
	}
	module, err := load()
	if err != nil {
		t.Fatal(err)
	}
	source, err := os.ReadFile("skills/dezirclip-theme/assets/forest.theme.json")
	if err != nil {
		t.Fatal(err)
	}

	var calls, allocated, freed, success, rejected, cancelled atomic.Int64
	record := func(phase int) {
		fds, err := os.ReadDir("/proc/self/fd")
		if err != nil {
			t.Fatal(err)
		}
		status, err := os.ReadFile("/proc/self/status")
		if err != nil {
			t.Fatal(err)
		}
		maps, err := os.ReadFile("/proc/self/maps")
		if err != nil {
			t.Fatal(err)
		}
		var rss, peak string
		for line := range strings.SplitSeq(string(status), "\n") {
			switch {
			case strings.HasPrefix(line, "VmRSS:"):
				rss = line
			case strings.HasPrefix(line, "VmHWM:"):
				peak = line
			}
		}
		t.Logf("phase=%d, calls=%d allocated=%d freed=%d successful=%d rejected=%d cancelled=%d, fd=%d go=%d segments=%d %s %s",
			phase, calls.Load(), allocated.Load(), freed.Load(), success.Load(), rejected.Load(), cancelled.Load(),
			len(fds), runtime.NumGoroutine(), bytes.Count(maps, []byte("/libdzc_native.so")), rss, peak)
	}
	record(0)
	for round := 1; round <= rounds; round++ {
		var wg sync.WaitGroup
		for range 4 {
			wg.Go(func() {
				for i := range 300 {
					input := bytes.Clone(source)
					if i%4 == 1 {
						input = []byte("{}")
					}
					fn, err := load()
					if err != nil || fn != module {
						t.Error("module was replaced")
						return
					}
					ctx, cancel := context.WithCancel(t.Context())
					probe := *fn
					probe.Free = func(ptr *byte, n uintptr) {
						fn.Free(ptr, n)
						freed.Add(1)
					}
					probe.Theme = func(ptr *byte, n uintptr, out **byte, size *uintptr) int32 {
						calls.Add(1)
						code := fn.Theme(ptr, n, out, size)
						if *out != nil {
							allocated.Add(1)
						}
						if i%4 == 2 {
							cancel() // Rust has returned an allocation, Go has not consumed it yet.
						}
						return code
					}
					if i%4 == 3 {
						cancel() // Already cancelled. Must not enter Rust.
					}
					value, err := probe.inspect(ctx, input)
					cancel()
					clear(input)
					switch i % 4 {
					case 0:
						if err != nil || value == nil || value.Id != "forest" {
							t.Errorf("result did not survive buffer release: %v", err)
							return
						}
						success.Add(1)
					case 1:
						if err == nil || errors.Is(err, context.Canceled) || value != nil {
							t.Error("missing invalid theme error")
							return
						}
						rejected.Add(1)
					default:
						if !errors.Is(err, context.Canceled) || value != nil {
							t.Error("cancelled call published a result")
							return
						}
						cancelled.Add(1)
					}
				}
			})
		}
		wg.Wait()
		if want := int64(round * 900); calls.Load() != want || allocated.Load() != want || freed.Load() != want {
			t.Fatalf("expected %d transfers, got calls=%d allocated=%d freed=%d", want, calls.Load(), allocated.Load(), freed.Load())
		}
		time.Sleep(2 * time.Second)
		record(round)
	}
}
