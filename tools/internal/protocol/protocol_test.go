package protocol

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/qiyuanhuakai/dezirclip/tools/internal/output"
)

func mustParse(t *testing.T, raw string) *node {
	t.Helper()
	v, e := parse([]byte(raw))
	if e != nil {
		t.Fatal(e)
	}
	return v
}

func TestPreserveSchemaOrderAndWidths(t *testing.T) {
	const raw = `{"z":18446744073709551615,"a":[-9223372036854775808,"<>",true,null,{},[]]}`
	n := mustParse(t, raw)
	var buf bytes.Buffer
	if err := n.write(&buf); err != nil || buf.String() != raw {
		t.Fatal(buf.String(), err)
	}
	for _, bad := range []string{`{"k":1,"\u006b":2}`, `[]{}`, `{"x":[}`, "\xff"} {
		if _, err := parse([]byte(bad)); err == nil {
			t.Fatal(bad)
		}
	}
	for _, width := range []string{"uint8", "int32", "uint64", "int64"} {
		w := widths[width]
		for _, b := range []struct {
			lo, hi string
			ok     bool
		}{{w.min, w.max, true}, {w.min, w.max + "0", false}, {"7", "6", false}, {"1.5", "2", false}} {
			s := mustParse(t, `{"type":"integer","x-wire-integer":"`+width+`","minimum":`+b.lo+`,"maximum":`+b.hi+`}`)
			if got, e := s.fieldTypes(); (e == nil) != b.ok || b.ok && got != w.types {
				t.Fatal(width, b, got, e)
			}
		}
	}
}

func TestRejectUnresolvedOrMixedReferences(t *testing.T) {
	defs := mustParse(t, `{"Entry":{}}`)
	settings := mustParse(t, `{"group":[{"key":"app.enabled"}]}`)
	for _, bad := range []string{
		`{"$ref":"https://example.org/#/$defs/Entry"}`,
		`{"$ref":"https://dezirclip.local/protocol/v1/a#/$defs/Missing"}`,
		`{"x-settings-catalog-keys":["group"]}`,
		`{"enum":[],"x-settings-catalog-keys":["missing"]}`,
		`{"enum":[],"x-settings-catalog-keys":["group","group"]}`,
		`{"enum":["app.enabled"],"x-settings-catalog-keys":["group"]}`,
	} {
		if err := localize(mustParse(t, bad), defs, settings); err == nil {
			t.Fatal(bad)
		}
	}
}
func TestSwiftRequiredNullableVersusOptional(t *testing.T) {
	const raw = `{"type":"object","properties":{"a":{"type":["string","null"],"minLength":1},"b":{"type":"boolean"}},"required":["a"],"additionalProperties":false}`
	var b strings.Builder
	if e := mustParse(t, raw).swiftStruct("Example", &b); e != nil {
		t.Fatal(e)
	}
	for _, want := range []string{"container.decode(Optional<String>.self, forKey: .a)", "container.contains(.b) ?", "try container.encode(a, forKey: .a)", "encodeIfPresent(b,", "unknown.stringValue", "a.unicodeScalars.count >= 1"} {
		if !strings.Contains(b.String(), want) {
			t.Fatal(want)
		}
	}
	for _, invalid := range []string{strings.Replace(raw, `["a"]`, `[]`, 1), strings.Replace(raw, "minLength", "unknownCheck", 1)} {
		if e := mustParse(t, invalid).swiftStruct("Example", &b); e == nil {
			t.Fatal(invalid)
		}
	}
}
func TestSettingsDefaults(t *testing.T) {
	const prefix = `{"key":"app.test","labelKey":"test","requiresRestart":false,`
	for _, bad := range []string{
		`"kind":"boolean","seedDefault":true`,
		`"kind":"integer","minimum":0,"maximum":5,"seedDefault":"6"`,
		`"kind":"enum","values":["a","b"],"optionLabelKeys":{"a":"only_a"}`,
		`"kind":"string","values":["a"]`,
	} {
		if _, err := readSetting(mustParse(t, prefix+bad+"}")); err == nil {
			t.Fatal(bad)
		}
	}
}

func TestRepositoryOutputsAndDrift(t *testing.T) {
	root := "../../.."
	files, err := Plan(root)
	if err != nil || len(files) != 7 {
		t.Fatal(len(files), err)
	}
	if err := output.Apply(root, files, true); err != nil {
		t.Fatal(err)
	}
	temp := filepath.Join(t.TempDir(), "协议 副本")
	if err := os.CopyFS(filepath.Join(temp, "protocol"), os.DirFS(filepath.Join(root, "protocol"))); err != nil {
		t.Fatal(err)
	}
	if err := output.Apply(temp, files, false); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(temp, "protocol/schema/envelope.schema.json")
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	updated := bytes.Replace(b, []byte(`"x-max-depth": 64`), []byte(`"x-max-depth": 63`), 1)
	if bytes.Equal(b, updated) {
		t.Fatal("update test fixture for new frame limits")
	}
	if err := os.WriteFile(path, updated, 0644); err != nil {
		t.Fatal(err)
	}
	next, err := Plan(temp)
	if err != nil {
		t.Fatal(err)
	}
	if err := output.Apply(temp, next, true); err == nil {
		t.Fatal("accepted stale bounds")
	}
	if err := output.Apply(temp, files, true); err != nil {
		t.Fatal("check modified the files", err)
	}
	c, err := readContract(temp)
	if err != nil {
		t.Fatal(err)
	}
	rules := c.defs.get("Request", "allOf")
	rules.list = append(rules.list, rules.list...)
	if _, _, err := c.settingCode(); err == nil {
		t.Fatal("accepted duplicate setting routes")
	}
}
