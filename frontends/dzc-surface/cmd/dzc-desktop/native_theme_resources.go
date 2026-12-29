package main

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"github.com/MoeForge/moego/json"
	"fmt"
	"io"
	"log"
	"os"
	"strings"
	"sync"

	"github.com/qiyuanhuakai/dezirclip/clients/go/client"
	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/internal/desktop/application"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/paint"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/themefile"
)

type nativeBundle struct {
	Format    string            `json:"format"`
	SHA256    string            `json:"sha256"`
	Size      int               `json:"size"`
	Resources []themefile.Asset `json:"resources"`
}

func bundleFor(entry *protocol.DesktopThemePackage) (nativeBundle, error) {
	var b nativeBundle
	if entry == nil || entry.Bundle == nil {
		return b, nil
	}
	if err := json.Unmarshal(*entry.Bundle, &b); err != nil || len(b.Resources) > themefile.MaxEntries-2 || b.Size < 1 || b.Size > themefile.MaxFile || len(b.SHA256) != 64 || (b.Format != "dezirotheme" && b.Format != "dzctheme") {
		return b, fmt.Errorf("invalid installed theme manifest")
	}
	return b, nil
}

// Only the Rust-verified manifest can name an asset. Never extract a path
// from a ZIP to disk or look up any asset outside this one archive.
func (b nativeBundle) read(data []byte) (*themefile.Resources, error) {
	if len(data) != b.Size || len(data) > themefile.MaxFile || fmt.Sprintf("%x", sha256.Sum256(data)) != b.SHA256 {
		return nil, fmt.Errorf("package differs from the inspected source")
	}
	r, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil || len(r.File) > themefile.MaxEntries {
		return nil, fmt.Errorf("invalid package directory")
	}
	entries := make(map[string]*zip.File)
	for _, f := range r.File {
		if !f.Mode().IsRegular() || entries[f.Name] != nil {
			return nil, fmt.Errorf("unexpected package member")
		}
		entries[f.Name] = f
	}
	files := make(map[string][]byte)
	total := 0
	for _, asset := range b.Resources {
		f := entries[asset.Path]
		if asset.Size <= 0 || asset.Size > themefile.MaxExpanded-total || f == nil || f.UncompressedSize64 != uint64(asset.Size) || files[asset.Path] != nil {
			return nil, fmt.Errorf("unexpected asset type or size")
		}
		body, e := f.Open()
		if e != nil {
			return nil, e
		}
		content, e := io.ReadAll(io.LimitReader(body, int64(asset.Size)+1))
		_ = body.Close()
		if e != nil || len(content) != asset.Size {
			return nil, fmt.Errorf("incomplete package resource")
		}
		files[asset.Path] = content
		total += asset.Size
	}
	return themefile.VerifyAssets(b.Resources, files)
}

// Only one installed archive is retained. An import preview gets its own
// resources, so canceling or failing an import never replaces live artwork.
type selectedResources struct {
	sync.Mutex
	revision uint64
	digest   string
	assets   *themefile.Resources
	pending  string
	done     chan struct{}
}

var installedArtwork selectedResources

func (cache *selectedResources) prepare(ctx context.Context, b nativeBundle, load func() ([]byte, error)) error {
	cache.Lock()
	if cache.digest == b.SHA256 && cache.pending == "" {
		cache.Unlock()
		return nil
	}
	if b.SHA256 != "" && cache.pending == b.SHA256 {
		done := cache.done
		cache.Unlock()
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-done:
		}
		cache.Lock()
		ok := cache.digest == b.SHA256
		cache.Unlock()
		if !ok {
			return fmt.Errorf("theme resource request superseded")
		}
		return nil
	}
	cache.revision++
	rev := cache.revision
	if len(b.Resources) == 0 {
		cache.assets, cache.digest, cache.pending, cache.done = nil, "", "", nil
		cache.Unlock()
		return nil
	}
	done := make(chan struct{})
	cache.pending, cache.done = b.SHA256, done
	cache.Unlock()
	defer close(done)
	data, err := load()
	var assets *themefile.Resources
	if err == nil {
		assets, err = b.read(data)
	}
	cache.Lock()
	defer cache.Unlock()
	if cache.revision == rev {
		cache.pending, cache.done = "", nil
		if err == nil && ctx.Err() == nil {
			cache.assets, cache.digest = assets, b.SHA256
		}
	}
	return err
}

func prepareNativeAppearance(ctx context.Context, owner *client.Client, state protocol.RuntimeState, values map[string]string) {
	var entry *protocol.DesktopThemePackage
	if strings.HasPrefix(values["app.theme"], "custom:") && strings.Contains(values["app.native_themes"], `"bundle"`) {
		_, entry = surfaceThemeSelection(values)
	}
	b, err := bundleFor(entry)
	if err == nil {
		err = installedArtwork.prepare(ctx, b, func() ([]byte, error) {
			return application.ReadThemePackage(ctx, owner, state, entry.Id, b.SHA256, b.Size)
		})
	}
	if err != nil && ctx.Err() == nil {
		log.Printf("Native theme artwork unavailable: %v", err)
	}
}

func installedThemeOptions(entry *protocol.DesktopThemePackage) (paint.Options, error) {
	b, err := bundleFor(entry)
	if err != nil || len(b.Resources) == 0 {
		return paint.Options{}, err
	}
	installedArtwork.Lock()
	defer installedArtwork.Unlock()
	if installedArtwork.digest != b.SHA256 || installedArtwork.assets == nil {
		return paint.Options{}, fmt.Errorf("theme resources unavailable")
	}
	return paint.Options{Resolve: installedArtwork.assets.Resolve}, nil
}

func localThemeOptions(entry *protocol.DesktopThemePackage, path string, opts paint.Options) (paint.Options, error) {
	b, err := bundleFor(entry)
	if err != nil || entry == nil || entry.Bundle == nil {
		return opts, err
	}
	before, err := os.Lstat(path)
	if err != nil || !before.Mode().IsRegular() || before.Size() != int64(b.Size) {
		return opts, fmt.Errorf("theme file changed")
	}
	file, err := os.Open(path)
	if err != nil {
		return opts, err
	}
	defer file.Close()
	after, err := file.Stat()
	if err != nil || !os.SameFile(before, after) || !after.Mode().IsRegular() {
		return opts, fmt.Errorf("theme source replaced")
	}
	data, err := io.ReadAll(io.LimitReader(file, int64(b.Size)+1))
	if err != nil {
		return opts, err
	}
	assets, err := b.read(data)
	if err == nil {
		opts.Resolve = assets.Resolve
	}
	return opts, err
}

func compileLocalTheme(entry *protocol.DesktopThemePackage, path string, opts paint.Options) (*nativeTheme, error) {
	options, err := localThemeOptions(entry, path, opts)
	if err != nil {
		return nil, err
	}
	return compileDesktopThemeWithOptions(entry, options)
}

// A failed preflight or stale settings ticket must not replace the live
// resource cache. The UI thread publishes this one immutable result only
// after the matching preference write was acknowledged.
type stagedTheme struct {
	entry  *protocol.DesktopThemePackage
	active *nativeTheme
	assets *themefile.Resources
	digest string
}

func (s *stagedTheme) publish() {
	installedArtwork.Lock()
	defer installedArtwork.Unlock()
	installedArtwork.revision++
	installedArtwork.assets, installedArtwork.digest = s.assets, s.digest
	installedArtwork.pending, installedArtwork.done = "", nil
}

func (s *stagedTheme) compile(ctx context.Context, owner *client.Client, state protocol.RuntimeState) error {
	b, err := bundleFor(s.entry)
	if err != nil {
		return err
	}
	var opts paint.Options
	if len(b.Resources) > 0 {
		data, err := application.ReadThemePackage(ctx, owner, state, s.entry.Id, b.SHA256, b.Size)
		if err != nil {
			return err
		}
		s.assets, err = b.read(data)
		if err != nil {
			return err
		}
		s.digest, opts.Resolve = b.SHA256, s.assets.Resolve
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	s.active, err = compileDesktopThemeWithOptions(s.entry, opts)
	return err
}
