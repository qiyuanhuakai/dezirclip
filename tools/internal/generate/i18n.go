package generate

import (
	"bytes"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io"
	"os"
	"path/filepath"
	"github.com/MoeForge/moego/regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/MoeForge/moego/json"
	"github.com/qiyuanhuakai/dezirclip/tools/internal/output"
)

const desktop = "frontends/dzc-surface/cmd/dzc-desktop"
const native = "frontends/dzc-surface/internal/desktop/native"

type catalog struct {
	Default string
	Themes  []struct{ ID, LabelKey, Name, Description string }
}

// Token decoding catches duplicate keys, including escaped spellings,
// before map assignment can silently discard a translation.
func dictionary(data []byte) (map[string]string, error) {
	d := json.NewDecoder(bytes.NewReader(data))
	if tok, e := d.Token(); e != nil || tok != json.Delim('{') {
		return nil, fmt.Errorf("expected a dictionary")
	}
	out := map[string]string{}
	for d.More() {
		key, e := d.Token()
		if e != nil {
			return nil, e
		}
		k, ok := key.(string)
		if !ok || strings.TrimSpace(k) == "" || out[k] != "" {
			return nil, fmt.Errorf("invalid or duplicate key %q", k)
		}
		var value string
		if err := d.Decode(&value); err != nil || strings.TrimSpace(value) == "" {
			return nil, fmt.Errorf("invalid or empty translation %q", k)
		}
		out[k] = value
	}
	if tok, e := d.Token(); e != nil || tok != json.Delim('}') {
		return nil, fmt.Errorf("incomplete dictionary")
	}
	if _, e := d.Token(); e != io.EOF {
		return nil, fmt.Errorf("unexpected trailing data")
	}
	return out, nil
}

func sourceKeys(root string, keys map[string]bool) error {
	for _, dir := range []string{desktop, native} {
		files, err := os.ReadDir(filepath.Join(root, dir))
		if err != nil {
			return err
		}
		for _, f := range files {
			name := f.Name()
			if f.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
				continue
			}
			if dir == desktop && !strings.HasPrefix(name, "native_main") && !strings.HasPrefix(name, "theme_preview") {
				continue
			}
			file, e := parser.ParseFile(token.NewFileSet(), filepath.Join(root, dir, name), nil, parser.SkipObjectResolution)
			if e != nil {
				return e
			}
			ast.Inspect(file, func(node ast.Node) bool {
				call, ok := node.(*ast.CallExpr)
				if !ok || len(call.Args) == 0 {
					return true
				}
				var fun *ast.Ident
				switch expr := call.Fun.(type) {
				case *ast.SelectorExpr:
					fun = expr.Sel
				case *ast.Ident:
					fun = expr
				}
				if fun == nil || fun.Name != "text" {
					return true
				}
				if lit, ok := call.Args[0].(*ast.BasicLit); ok && lit.Kind == token.STRING {
					key, _ := strconv.Unquote(lit.Value)
					keys[key] = true
				}
				return true
			})
		}
	}
	return nil
}

func usedKeys(root string) (map[string]bool, error) {
	keys := map[string]bool{}
	if err := sourceKeys(root, keys); err != nil {
		return nil, err
	}
	// Dynamic labels come from the same setting groups and theme catalogue
	// as the desktop. Snapshot-only keys have no associated GUI.
	var groups map[string]json.RawMessage
	if err := decode(root, "protocol/settings.catalog.json", &groups); err != nil {
		return nil, err
	}
	delete(groups, "desktopSnapshotExtraKeys")
	for group, data := range groups {
		var entries []struct {
			LabelKey        string
			OptionLabelKeys map[string]string
		}
		if err := json.Unmarshal(data, &entries); err != nil {
			return nil, fmt.Errorf("%s: %w", group, err)
		}
		for _, entry := range entries {
			keys[entry.LabelKey] = true
			for _, key := range entry.OptionLabelKeys {
				keys[key] = true
			}
		}
	}
	var themes catalog
	if err := decode(root, "design/themes.json", &themes); err != nil {
		return nil, err
	}
	for _, theme := range themes.Themes {
		keys[theme.LabelKey] = true
	}
	return keys, nil
}

var placeholder = regexp.MustCompile(`\{[a-zA-Z0-9_.]+\}`)

func arguments(s string) []string {
	args := placeholder.FindAllString(s, -1)
	slices.Sort(args)
	return args
}

func messages(root string) ([]output.File, error) {
	keys, err := usedKeys(root)
	if err != nil {
		return nil, err
	}
	var all [3]map[string]string
	for i, lang := range []string{"en", "zh", "tw"} {
		data, e := read(root, "design/locales/"+lang+".json")
		if e != nil {
			return nil, e
		}
		dict, e := dictionary(data)
		if e != nil {
			return nil, fmt.Errorf("%s: %w", lang, e)
		}
		for key := range keys {
			if dict[key] == "" {
				return nil, fmt.Errorf("missing %s translation %q", lang, key)
			}
		}
		if i > 0 {
			for k, v := range all[0] {
				if dict[k] == "" || !slices.Equal(arguments(v), arguments(dict[k])) {
					return nil, fmt.Errorf("%s key or placeholder mismatch %q", lang, k)
				}
			}
			for k := range dict {
				if all[0][k] == "" {
					return nil, fmt.Errorf("missing en translation %q", k)
				}
			}
		}
		all[i] = dict
	}
	for _, dict := range all {
		for k := range dict {
			if !keys[k] {
				delete(dict, k)
			}
		}
	}
	data, err := encode(struct {
		EN map[string]string `json:"en"`
		ZH map[string]string `json:"zh"`
		TW map[string]string `json:"tw"`
	}{all[0], all[1], all[2]}, true)
	if err != nil {
		return nil, err
	}
	return []output.File{{Name: desktop + "/native-main-messages.json", Text: true, Data: data}}, nil
}
