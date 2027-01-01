package protocol

import (
	"os"
	"slices"
	"strings"
	"testing"
)

// The envelope includes private desktop methods. Keep the public table
// complete without fixing the size or layout of the private method set.
func TestPublicV1Catalog(t *testing.T) {
	data, err := os.ReadFile("../../../protocol/schema/envelope.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	envelope := mustParse(t, string(data))
	methods := envelope.get("$defs", "Method", "enum")
	if methods == nil || len(methods.list) == 0 {
		t.Fatal("missing v1 method enum")
	}
	var want, got []string
	for _, method := range methods.list {
		if name := method.text(); !strings.HasPrefix(name, "desktop.") {
			want = append(want, name)
		}
	}
	doc, err := os.ReadFile("../../../protocol/README.md")
	if err != nil {
		t.Fatal(err)
	}
	_, body, ok := strings.Cut(string(doc), "## Public v1 methods")
	if !ok {
		t.Fatal("missing public method table")
	}
	body, _, _ = strings.Cut(body, "\n## ")
	for line := range strings.Lines(body) {
		if !strings.HasPrefix(line, "|") {
			continue
		}
		cols := strings.Split(line, "|")
		if len(cols) < 4 {
			t.Fatal("malformed public method row")
		}
		// Only inline code in the methods column declares public names.
		parts := strings.Split(cols[2], "`")
		for i := 1; i < len(parts); i += 2 {
			got = append(got, parts[i])
		}
	}
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Fatalf("public method contract drift:\ntable %v\nwire %v", got, want)
	}
}
