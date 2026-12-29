package generate

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/qiyuanhuakai/dezirclip/tools/internal/output"
)

func emoji(root string) ([]output.File, error) {
	const src = "assets/catalogs/"
	const dst = "frontends/dzc-surface/internal/characterassets/"
	previews, err := os.ReadDir(filepath.Join(root, src, "character-previews"))
	if err != nil {
		return nil, err
	}
	if len(previews) == 0 {
		return nil, errors.New("no character previews")
	}
	files := map[string]bool{}
	var out []output.File
	add := func(from, to string) error {
		path := filepath.Join(root, src, from)
		info, e := os.Lstat(path)
		if e != nil {
			return e
		}
		if !info.Mode().IsRegular() || info.Size() == 0 {
			return fmt.Errorf("invalid asset %s", path)
		}
		b, e := os.ReadFile(path)
		if e != nil {
			return e
		}
		out = append(out, output.File{Name: dst + to, Data: b})
		return nil
	}
	if err := add("emoji.json", "emoji.json"); err != nil {
		return nil, err
	}
	for _, preview := range previews {
		name := preview.Name()
		files[name] = true
		if err := add("character-previews/"+name, "previews/"+name); err != nil {
			return nil, err
		}
	}
	existing, err := os.ReadDir(filepath.Join(root, dst, "previews"))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	for _, p := range existing {
		if !files[p.Name()] {
			return nil, fmt.Errorf("unexpected embedded preview %q; review before removing", p.Name())
		}
	}
	return out, nil
}
