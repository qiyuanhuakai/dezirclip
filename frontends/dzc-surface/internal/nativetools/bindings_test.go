package nativetools

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"unsafe"

	"github.com/egoist/mygo/ffi"
	"github.com/qiyuanhuakai/dezirclip/clients/go/client"
)

func TestModulePathsAndOverrides(t *testing.T) {
	for _, tt := range []struct{ exe, os, want string }{
		{"A/Contents/MacOS/dzc-desktop", "darwin", "A/Contents/Frameworks/libdzc_native.dylib"},
		{"A/dzc-desktop", "darwin", "A/libdzc_native.dylib"},
		{"D/usr/bin/dzc-desktop", "linux", "D/usr/bin/libdzc_native.so"},
		{"A/dzc-desktop.exe", "windows", "A/dzc_native.dll"},
	} {
		if got := location(filepath.FromSlash(tt.exe), tt.os); got != filepath.FromSlash(tt.want) {
			t.Fatal(got)
		}
	}
	t.Setenv(ffi.EnvVar(name), "outside")
	if _, err := open(); err == nil {
		t.Fatal("accepted library override")
	}
	var fn bindings
	fn.Matches = func(p *byte, n uintptr) uint32 {
		if string(unsafe.Slice(p, n)) == "dzc-native-v1:1@src:win" {
			return 1
		}
		return 0
	}
	if !fn.matches("1@src", "win") || fn.matches("2@src", "win") || fn.matches("1@src", "linux") {
		t.Fatal("identity")
	}
}

func TestNativeOutputOwnershipAndCancellation(t *testing.T) {
	for _, status := range []int32{0, 1, 2, 3} {
		for _, cancelDuring := range []bool{false, true} {
			ctx, cancel := context.WithCancel(context.Background())
			var fn bindings
			n := 0
			raw := []byte(`{"id":"unique","version":1,"name":"Owned"}`)
			fn.Theme = func(_ *byte, _ uintptr, p **byte, size *uintptr) int32 {
				if cancelDuring {
					cancel()
				}
				if status <= 1 {
					*p = &raw[0]
					*size = uintptr(len(raw))
				}
				return status
			}
			fn.Free = func(p *byte, size uintptr) {
				if p != &raw[0] || int(size) != len(raw) {
					t.Fatal("mismatched free")
				}
				n++
				clear(raw)
			}
			item, err := fn.inspect(ctx, []byte{1})
			if cancelDuring && !errors.Is(err, context.Canceled) {
				t.Fatal(err)
			}
			if !cancelDuring && status == 0 && (err != nil || item.Name != "Owned" || item.Id != "unique") {
				t.Fatal(item, err)
			}
			if !cancelDuring && status == 1 && (err == nil || err.Error()[0] != '{') {
				t.Fatal(err)
			}
			if status > 0 && err == nil {
				t.Fatal("compiler error lost")
			}
			cancel()
			if _, err := fn.inspect(ctx, []byte{2}); !errors.Is(err, context.Canceled) {
				t.Fatal(err)
			}
			if status <= 1 && n != 1 || status > 1 && n != 0 {
				t.Fatal("free count", n)
			}
		}
	}
	var fn bindings
	if _, err := fn.inspect(context.Background(), make([]byte, maxSource+1)); err == nil {
		t.Fatal("too large")
	}
	fn.Theme = func(*byte, uintptr, **byte, *uintptr) int32 { return 0 }
	if _, err := fn.inspect(context.Background(), []byte{1}); !errors.Is(err, client.ErrProtocol) {
		t.Fatal(err)
	}
}

func TestInstalledModule(t *testing.T) {
	if os.Getenv("DZC_TEST_NATIVE_TOOLS") != "1" {
		t.Skip("requires an assembled native module")
	}
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() {
			for range 30 {
				if err := Check(); err != nil {
					t.Error(err)
					return
				}
			}
		})
	}
	wg.Wait()
}
