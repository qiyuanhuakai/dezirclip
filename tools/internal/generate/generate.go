// Package generate prepares complete outputs before applying any changes.
package generate

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"unicode/utf8"

	"github.com/MoeForge/moego/json"
	"github.com/qiyuanhuakai/dezirclip/tools/internal/output"
	"github.com/qiyuanhuakai/dezirclip/tools/internal/protocol"
)

func read(root, name string) ([]byte, error) {
	data, err := os.ReadFile(filepath.Join(root, name))
	if err == nil && !utf8.Valid(data) {
		return nil, fmt.Errorf("%s: invalid UTF-8", name)
	}
	return data, err
}

func decode(root, name string, v any) error {
	data, err := read(root, name)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(data, v); err != nil {
		return fmt.Errorf("%s: %w", name, err)
	}
	return nil
}

func encode(v any, pretty bool) ([]byte, error) {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if pretty {
		enc.SetIndent("", "  ")
	}
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	if pretty {
		return b.Bytes(), nil
	}
	return bytes.TrimSuffix(b.Bytes(), []byte("\n")), nil
}

type Options struct {
	Check                    bool
	Refresh                  bool
	Native, Presets, Artwork string
}

func Run(root, name string, opts Options) (int, error) {
	var files []output.File
	for _, task := range []struct {
		key  string
		plan func(string) ([]output.File, error)
	}{
		{"protocol", protocol.Plan},
		{"i18n", messages},
		{"emoji", func(root string) ([]output.File, error) { return emoji(root, opts.Artwork) }},
		{"themes", func(root string) ([]output.File, error) { return themePlan(root, opts) }},
	} {
		if name != "" && task.key != name {
			continue
		}
		planned, err := task.plan(root)
		if err != nil {
			return 0, fmt.Errorf("%s: %w", task.key, err)
		}
		files = append(files, planned...)
	}
	if len(files) == 0 {
		return 0, fmt.Errorf("unknown generator %q", name)
	}
	return len(files), output.Apply(root, files, opts.Check)
}
