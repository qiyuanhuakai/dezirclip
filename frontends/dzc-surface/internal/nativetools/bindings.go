// Package nativetools binds only the offline module next to this desktop.
// The normal Host client and its headless consumers do not import MyGo.
package nativetools

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"unsafe"

	"github.com/egoist/mygo/ffi"
	"github.com/qiyuanhuakai/dezirclip/clients/go/client"
	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/internal/buildinfo"
)

const maxSource = 8 << 20
const name = "dzc_native"

type bindings struct {
	Matches func(*byte, uintptr) uint32                  `ffi:"dzc_native_v1_matches"`
	Theme   func(*byte, uintptr, **byte, *uintptr) int32 `ffi:"dzc_native_v1_theme"`
	Free    func(*byte, uintptr)                         `ffi:"dzc_native_v1_free"`
}

// MyGo opens a process-lifetime handle. Resolve it once per preview process,
// including negative lookups, without trying a searched system library.
var load = sync.OnceValues(open)

func location(exe, platform string) string {
	dir := filepath.Dir(exe)
	if platform == "darwin" && filepath.Base(dir) == "MacOS" && filepath.Base(filepath.Dir(dir)) == "Contents" {
		dir = filepath.Join(filepath.Dir(dir), "Frameworks")
	}
	return filepath.Join(dir, map[string]string{"darwin": "libdzc_native.dylib", "linux": "libdzc_native.so", "windows": "dzc_native.dll"}[platform])
}

func open() (*bindings, error) {
	if os.Getenv(ffi.EnvVar(name)) != "" {
		return nil, errors.New("native tool overrides are not supported")
	}
	exe, err := os.Executable()
	if err != nil || !filepath.IsAbs(exe) {
		return nil, errors.New("cannot locate desktop executable")
	}
	want := location(exe, runtime.GOOS)
	info, err := os.Lstat(want)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, errors.New("expected a regular offline module")
	}
	lib := ffi.New(name, nil)
	path, err := lib.Path()
	if err != nil {
		return nil, err
	}
	if filepath.Clean(path) != want {
		return nil, errors.New("refusing an external offline module")
	}
	var fn bindings
	if err = lib.Bind(&fn); err != nil {
		return nil, err
	}
	if !fn.matches(buildinfo.BuildID, buildinfo.Target) {
		return nil, errors.New("incompatible offline module identity or ABI")
	}
	return &fn, nil
}

func (fn *bindings) matches(build, target string) bool {
	id := []byte("dzc-native-v1:" + build + ":" + target)
	return fn.Matches(&id[0], uintptr(len(id))) == 1
}

// InspectTheme executes in the offline preview process, never the active
// clipboard UI. Only a loading failure can select the original bundled CLI.
func InspectTheme(ctx context.Context, source []byte) (*protocol.DesktopThemePackage, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	fn, err := load()
	if err != nil {
		return client.InspectTheme(ctx, source)
	}
	return fn.inspect(ctx, source)
}

// Rust does bounded synchronous work on the calling thread and borrows no
// pointers after return. Cancellation never frees memory under a running
// operation. Only the owned Go DTO can escape this function.
func (fn *bindings) inspect(ctx context.Context, source []byte) (*protocol.DesktopThemePackage, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if len(source) == 0 || len(source) > maxSource {
		return nil, errors.New("expected a non-empty theme up to 8 MiB")
	}
	var out *byte
	var size uintptr
	status := fn.Theme(&source[0], uintptr(len(source)), &out, &size)
	runtime.KeepAlive(source)
	if out != nil {
		defer fn.Free(out, size)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if status != 0 && status != 1 {
		return nil, fmt.Errorf("offline theme parser failed (%d)", status)
	}
	if out == nil || size == 0 || size > maxSource {
		return nil, client.ErrProtocol
	}
	raw := unsafe.Slice(out, size)
	if status == 1 {
		return nil, errors.New(string(raw))
	}
	entry, err := client.DecodePreviewTheme(raw)
	if cancelled := ctx.Err(); cancelled != nil {
		return nil, cancelled
	}
	return entry, err
}

// Check exercises the actual installed ABI, with no CLI fallback, profile or UI.
func Check() error {
	fn, err := load()
	if err != nil {
		return err
	}
	const sample = `{"format":"dezirclip-theme","version":1,"id":"probe","name":"Probe","base":"macos","css":"body.theme-custom { color: #112233; }"}`
	for range 3 {
		t, err := fn.inspect(context.Background(), []byte(sample))
		if err != nil {
			return err
		}
		if t.Id != "probe" {
			return client.ErrProtocol
		}
		if _, err := fn.inspect(context.Background(), []byte("{}")); err == nil {
			return errors.New("offline module accepted invalid theme")
		}
	}
	return nil
}
