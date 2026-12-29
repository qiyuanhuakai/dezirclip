package generate

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/MoeForge/moego/png"
	"golang.org/x/image/draw"
	"golang.org/x/image/font/sfnt"

	"github.com/qiyuanhuakai/dezirclip/tools/internal/output"
)

const (
	catalogDir   = "assets/catalogs/"
	artDir       = catalogDir + "character-previews/"
	characterDir = "frontends/dzc-surface/internal/characterassets/"
	columns      = 16
	tile         = 48
)

type group struct {
	ID      string `json:"id"`
	Entries []struct {
		Value string `json:"value"`
	} `json:"entries"`
}

type previewFont struct {
	Asset      string `json:"asset"`
	Family     string `json:"family"`
	Characters string `json:"characters"`
}

type previewManifest struct {
	Flags   []string      `json:"flags"`
	Columns int           `json:"columns"`
	Tile    int           `json:"tile"`
	Fonts   []previewFont `json:"fonts"`
}

func asset(root, name string) ([]byte, error) {
	path := filepath.Join(root, name)
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() == 0 || info.Size() > 16<<20 {
		return nil, fmt.Errorf("invalid character asset %q", name)
	}
	return os.ReadFile(path)
}

func catalogValues(root string) ([]string, []rune, error) {
	var cat struct{ Emoji, Symbols []group }
	if err := decode(root, catalogDir+"emoji.json", &cat); err != nil {
		return nil, nil, err
	}
	var flags []string
	seen := map[string]bool{}
	for _, g := range cat.Emoji {
		if g.ID != "flags" {
			continue
		}
		for _, e := range g.Entries {
			if seen[e.Value] || e.Value == "" {
				return nil, nil, errors.New("empty or duplicate flag")
			}
			flags = append(flags, e.Value)
			seen[e.Value] = true
		}
	}
	var points []rune
	for _, g := range cat.Symbols {
		for _, e := range g.Entries {
			r, n := utf8.DecodeRuneInString(e.Value)
			if n == 0 || n != len(e.Value) {
				return nil, nil, errors.New("expected a single code point for each symbol")
			}
			points = append(points, r)
		}
	}
	if len(flags) == 0 || len(flags) > 2048 || len(points) == 0 {
		return nil, nil, errors.New("invalid flag or symbol count")
	}
	slices.Sort(points)
	return flags, slices.Compact(points), nil
}

func bounds(flags []string) image.Rectangle {
	return image.Rect(0, 0, columns*tile, ((len(flags)+columns-1)/columns)*tile)
}

// Refresh explicitly from a pinned, unpacked Twemoji assets/72x72 directory.
// No network fetch or arbitrary archive extraction is part of generation.
func atlas(source string, flags []string) ([]byte, error) {
	img := image.NewNRGBA(bounds(flags))
	for i, value := range flags {
		var hex []string
		for _, r := range value {
			if r != 0xfe0f {
				hex = append(hex, fmt.Sprintf("%x", r))
			}
		}
		name := strings.Join(hex, "-") + ".png"
		b, err := asset(source, name)
		if err != nil {
			return nil, err
		}
		p, err := decodePNG(b, image.Rect(0, 0, 72, 72))
		if err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
		x, y := i%columns*tile, i/columns*tile
		draw.CatmullRom.Scale(img, image.Rect(x, y, x+tile, y+tile), p, p.Bounds(), draw.Src, nil)
	}
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

func decodePNG(b []byte, want image.Rectangle) (image.Image, error) {
	c, err := png.DecodeConfig(bytes.NewReader(b))
	if err != nil {
		return nil, err
	}
	if c.Width != want.Dx() || c.Height != want.Dy() {
		return nil, fmt.Errorf("wrong image size %dx%d, want %dx%d", c.Width, c.Height, want.Dx(), want.Dy())
	}
	return png.Decode(bytes.NewReader(b))
}

func emoji(root, artwork string) ([]output.File, error) {
	flags, points, err := catalogValues(root)
	if err != nil {
		return nil, err
	}
	manifest := previewManifest{Flags: flags, Columns: columns, Tile: tile}
	catalog, err := asset(root, catalogDir+"emoji.json")
	if err != nil {
		return nil, err
	}
	out := []output.File{{Name: characterDir + "emoji.json", Data: catalog}}
	var imageBytes []byte
	if artwork != "" {
		imageBytes, err = atlas(artwork, flags)
		if err != nil {
			return nil, err
		}
		order, err := encode(flags, false)
		if err != nil {
			return nil, err
		}
		out = append(out, output.File{Name: catalogDir + "flags.json", Data: append(order, '\n')}, output.File{Name: artDir + "flags.png", Data: imageBytes})
	} else {
		var order []string
		if err := decode(root, catalogDir+"flags.json", &order); err != nil {
			return nil, err
		}
		if !slices.Equal(order, flags) {
			return nil, errors.New("flag order changed: regenerate with --artwork DIR")
		}
		imageBytes, err = asset(root, artDir+"flags.png")
		if err != nil {
			return nil, err
		}
	}
	if _, err := decodePNG(imageBytes, bounds(flags)); err != nil {
		return nil, fmt.Errorf("flag atlas: %w", err)
	}
	files := map[string][]byte{"flags.png": imageBytes}
	var buf sfnt.Buffer
	licenses := []string{"NOTICE.md", "TWEMOJI-LICENSE.txt"}
	// Subsets are reviewed binary inputs. Derive the mapping from their real
	// cmap, in fallback order, so an absent glyph can never silently ship.
	for _, name := range []string{"symbols.ttf", "music.ttf", "math.ttf", "text.ttf", "basic.otf", "extended.otf"} {
		data, err := asset(root, artDir+name)
		if err != nil {
			return nil, err
		}
		f, err := sfnt.Parse(data)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
		family, err := f.Name(&buf, sfnt.NameIDFamily)
		stem, _, _ := strings.Cut(name, ".")
		if err != nil || family != "DezirClip "+strings.ToUpper(stem[:1])+stem[1:]+" Preview" {
			return nil, fmt.Errorf("wrong preview family for %s: %q", name, family)
		}
		var chars strings.Builder
		rest := points[:0]
		for _, r := range points {
			id, err := f.GlyphIndex(&buf, r)
			if err != nil {
				return nil, err
			}
			if id == 0 {
				rest = append(rest, r)
			} else {
				chars.WriteRune(r)
			}
		}
		points = rest
		manifest.Fonts = append(manifest.Fonts, previewFont{name, family, chars.String()})
		licenses = append(licenses, strings.ToUpper(stem)+"-OFL.txt")
		files[name] = data
	}
	if len(points) > 0 {
		return nil, fmt.Errorf("missing previews for %d symbols, starting with %U", len(points), points[0])
	}
	for _, name := range licenses {
		data, err := asset(root, artDir+name)
		if err != nil {
			return nil, err
		}
		files[name] = data
	}
	encoded, err := encode(manifest, false)
	if err != nil {
		return nil, err
	}
	files["previews.json"] = append(encoded, '\n')
	for _, dir := range []string{artDir, characterDir + "previews/"} {
		existing, err := os.ReadDir(filepath.Join(root, dir))
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return nil, err
		}
		for _, p := range existing {
			if _, ok := files[p.Name()]; !ok || (dir == artDir && p.Name() == "previews.json") {
				return nil, fmt.Errorf("unexpected preview %q; review before removing", dir+p.Name())
			}
		}
	}
	var names []string
	for name := range files {
		names = append(names, name)
	}
	slices.Sort(names)
	for _, name := range names {
		out = append(out, output.File{Name: characterDir + "previews/" + name, Data: files[name]})
	}
	return out, nil
}
