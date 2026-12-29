// Package protocol generates the wire contracts without invoking a language toolchain.
package protocol

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/MoeForge/moego/json"
	"github.com/qiyuanhuakai/dezirclip/tools/internal/output"
)

// Object order determines the public field and initializer order. Preserve
// integer literals as json.Number, including both ends of the 64-bit range.
type node struct {
	keys []string
	obj  map[string]*node
	list []*node
	val  any
}

func object() *node { return &node{obj: make(map[string]*node)} }
func (n *node) add(k string, v *node) error {
	if n.obj[k] != nil {
		return fmt.Errorf("duplicate key %q", k)
	}
	n.keys = append(n.keys, k)
	n.obj[k] = v
	return nil
}
func (n *node) get(path ...string) *node {
	for _, k := range path {
		if n == nil {
			return nil
		}
		n = n.obj[k]
	}
	return n
}
func (n *node) text() string {
	if n == nil {
		return ""
	}
	s, _ := n.val.(string)
	return s
}
func (n *node) str(k string) string { return n.get(k).text() }
func (n *node) strings() ([]string, error) {
	if n == nil || n.list == nil {
		return nil, fmt.Errorf("expected string array")
	}
	var result []string
	for _, item := range n.list {
		s, ok := item.val.(string)
		if !ok || slices.Contains(result, s) {
			return nil, fmt.Errorf("expected unique string values, got %v", item.val)
		}
		result = append(result, s)
	}
	return result, nil
}
func readValue(dec *json.Decoder, depth int) (*node, error) {
	if depth > 128 {
		return nil, fmt.Errorf("excessive nesting")
	}
	token, err := dec.Token()
	if err != nil {
		return nil, err
	}
	var n *node
	switch token {
	case json.Delim('{'):
		n = object()
		for dec.More() {
			key, err := dec.Token()
			if err != nil {
				return nil, err
			}
			k, ok := key.(string)
			if !ok {
				return nil, fmt.Errorf("expected property name")
			}
			v, err := readValue(dec, depth+1)
			if err != nil {
				return nil, fmt.Errorf("%s: %w", k, err)
			}
			if err = n.add(k, v); err != nil {
				return nil, err
			}
		}
	case json.Delim('['):
		n = &node{list: []*node{}}
		for dec.More() {
			v, err := readValue(dec, depth+1)
			if err != nil {
				return nil, err
			}
			n.list = append(n.list, v)
		}
	default:
		return &node{val: token}, nil
	}
	_, err = dec.Token()
	return n, err
}
func parse(data []byte) (*node, error) {
	if !utf8.Valid(data) {
		return nil, fmt.Errorf("invalid UTF-8")
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	n, err := readValue(dec, 0)
	if err != nil {
		return nil, err
	}
	if _, err = dec.Token(); err != io.EOF {
		return nil, fmt.Errorf("trailing JSON")
	}
	return n, nil
}
func load(path string) (*node, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	n, err := parse(data)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return n, nil
}

// Emit a JSON value in source order. All scalars come from the token decoder.
func (n *node) write(b *bytes.Buffer) error {
	switch {
	case n.obj != nil:
		b.WriteByte('{')
		for i, k := range n.keys {
			if i > 0 {
				b.WriteByte(',')
			}
			if err := (&node{val: k}).write(b); err != nil {
				return err
			}
			b.WriteByte(':')
			if err := n.obj[k].write(b); err != nil {
				return err
			}
		}
		b.WriteByte('}')
	case n.list != nil:
		b.WriteByte('[')
		for i, v := range n.list {
			if i > 0 {
				b.WriteByte(',')
			}
			if err := v.write(b); err != nil {
				return err
			}
		}
		b.WriteByte(']')
	default:
		enc := json.NewEncoder(b)
		enc.SetEscapeHTML(false)
		if err := enc.Encode(n.val); err != nil {
			return err
		}
		b.Truncate(b.Len() - 1)
	}
	return nil
}

const catalogKey = "x-settings-catalog-keys"

func localize(n, defs, settings *node) error {
	if ref := n.get("$ref"); ref != nil {
		path, target, ok := strings.Cut(ref.text(), "#/$defs/")
		if !ok || !strings.HasPrefix(path, "https://dezirclip.local/protocol/v1/") || defs.get(target) == nil {
			return fmt.Errorf("nonlocal or unknown reference %q", ref.text())
		}
		ref.val = "#/$defs/" + target
	}
	if groups := n.get(catalogKey); groups != nil {
		ids, err := groups.strings()
		if err != nil || len(ids) == 0 {
			return fmt.Errorf("invalid catalog groups")
		}
		values := n.get("enum")
		if values == nil || values.list == nil {
			return fmt.Errorf("catalog requires enum")
		}
		for _, id := range ids {
			group := settings.get(id)
			if group == nil || id == extraKeys || group.list == nil {
				return fmt.Errorf("unknown settings group %s", id)
			}
			for _, item := range group.list {
				values.list = append(values.list, &node{val: item.str("key")})
			}
		}
		if _, err := values.strings(); err != nil {
			return fmt.Errorf("settings enum: %w", err)
		}
		delete(n.obj, catalogKey)
		n.keys = slices.DeleteFunc(n.keys, func(k string) bool { return k == catalogKey })
	}
	for _, k := range n.keys {
		if err := localize(n.obj[k], defs, settings); err != nil {
			return fmt.Errorf("%s: %w", k, err)
		}
	}
	for _, item := range n.list {
		if err := localize(item, defs, settings); err != nil {
			return err
		}
	}
	return nil
}

type contract struct {
	defs, settings *node
	frame, depth   string
}

func readContract(root string) (*contract, error) {
	dir := filepath.Join(root, "protocol")
	settings, err := load(filepath.Join(dir, "settings.catalog.json"))
	if err != nil {
		return nil, err
	}
	c := &contract{defs: object(), settings: settings}
	paths, err := os.ReadDir(filepath.Join(dir, "schema"))
	if err != nil {
		return nil, err
	}
	for _, path := range paths {
		if !strings.HasSuffix(path.Name(), ".schema.json") {
			continue
		}
		doc, err := load(filepath.Join(dir, "schema", path.Name()))
		if err != nil {
			return nil, err
		}
		defs := doc.get("$defs")
		if defs == nil || defs.obj == nil {
			return nil, fmt.Errorf("%s: missing definitions", path.Name())
		}
		for _, name := range defs.keys {
			if err := c.defs.add(name, defs.obj[name]); err != nil {
				return nil, fmt.Errorf("%s: %w", path.Name(), err)
			}
		}
		if path.Name() == "envelope.schema.json" {
			frame, e := integer(doc.get("x-max-frame-bytes"))
			depth, d := integer(doc.get("x-max-depth"))
			if e != nil || d != nil || frame.Sign() <= 0 || depth.Sign() <= 0 || !frame.IsInt64() || !depth.IsInt64() {
				return nil, fmt.Errorf("invalid envelope limits")
			}
			c.frame, c.depth = frame.String(), depth.String()
		}
	}
	if c.frame == "" {
		return nil, fmt.Errorf("no envelope schema")
	}
	if err := localize(c.defs, c.defs, settings); err != nil {
		return nil, err
	}
	return c, nil
}

func Plan(root string) ([]output.File, error) {
	c, err := readContract(root)
	if err != nil {
		return nil, err
	}
	bundle := object()
	bundle.add("$schema", &node{val: "https://json-schema.org/draft/2020-12/schema"})
	bundle.add("$defs", c.defs)
	var compact, pretty bytes.Buffer
	if err = bundle.write(&compact); err != nil {
		return nil, err
	}
	if err = json.Indent(&pretty, compact.Bytes(), "", "  "); err != nil {
		return nil, err
	}
	pretty.WriteByte('\n')
	rust, goCode, err := c.wire()
	if err != nil {
		return nil, err
	}
	swift, err := c.swift()
	if err != nil {
		return nil, err
	}
	rsSettings, goSettings, err := c.settingCode()
	if err != nil {
		return nil, err
	}
	const rs = "crates/dzc-protocol/src/"
	const goDir = "clients/go/protocol/"
	return []output.File{
		{Name: rs + "wire/schema.json", Data: pretty.Bytes(), Text: true},
		{Name: goDir + "schema.json", Data: pretty.Bytes(), Text: true},
		{Name: rs + "wire/generated.rs", Data: []byte(rust), Text: true},
		{Name: goDir + "generated.go", Data: []byte(goCode), Text: true},
		{Name: "clients/swift/Sources/DzcProtocol/Generated.swift", Data: []byte(swift), Text: true},
		{Name: rs + "settings.rs", Data: []byte(rsSettings), Text: true},
		{Name: goDir + "settings.go", Data: []byte(goSettings), Text: true},
	}, nil
}
