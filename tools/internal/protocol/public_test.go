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
	capabilities, err := os.ReadFile("../../../protocol/schema/capabilities.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	permissions := mustParse(t, string(capabilities)).get("$defs", "Permission", "enum")
	if permissions == nil || len(permissions.list) == 0 {
		t.Fatal("missing v1 permission enum")
	}
	var wantPermissions, gotPermissions []string
	for _, value := range permissions.list {
		if p := value.text(); !strings.HasPrefix(p, "desktop_") {
			wantPermissions = append(wantPermissions, p)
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
	names := func(column string) []string {
		t.Helper()
		parts := strings.Split(column, "`")
		if len(parts)%2 == 0 {
			t.Fatal("incomplete inline name", column)
		}
		var out []string
		for i := 1; i < len(parts); i += 2 {
			out = append(out, parts[i])
		}
		return out
	}
	for line := range strings.Lines(body) {
		if !strings.HasPrefix(line, "|") {
			continue
		}
		cols := strings.Split(line, "|")
		if len(cols) != 6 {
			t.Fatal("malformed public method row")
		}
		// Inline examples in the conditions column are not declarations.
		methods, grants := names(cols[2]), names(cols[3])
		if len(methods) != 0 && len(grants) == 0 && strings.TrimSpace(cols[3]) != "—" {
			t.Fatal("missing permission or explicit dash", line)
		}
		got = append(got, methods...)
		gotPermissions = append(gotPermissions, grants...)
	}
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Fatalf("public method contract drift:\ntable %v\nwire %v", got, want)
	}
	slices.Sort(gotPermissions)
	slices.Sort(wantPermissions)
	gotPermissions = slices.Compact(gotPermissions)
	if !slices.Equal(gotPermissions, wantPermissions) {
		t.Fatalf("public permission contract drift:\ntable %v\nwire %v", gotPermissions, wantPermissions)
	}
}
