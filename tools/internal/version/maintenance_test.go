package version

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFeatureFormRetiresOnlyAtStable(t *testing.T) {
	root := t.TempDir()
	file := filepath.Join(root, ".github", "ISSUE_TEMPLATE", "feature_request.yml")
	if err := os.MkdirAll(filepath.Dir(file), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte("name: Feature"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, v := range []string{"0.5.0", "0.5.1", "1.0.0-rc.1", "1.0.0-rc.10"} {
		if e := checkIssueForm(root, v); e != nil {
			t.Fatalf("%s: %v", v, e)
		}
	}
	for _, v := range []string{"1.0.0", "1.0.1", "1.0.2-rc.1"} {
		if e := checkIssueForm(root, v); e == nil {
			t.Fatal("feature form accepted during maintenance", v)
		}
	}
	if b, e := os.ReadFile(file); e != nil || string(b) != "name: Feature" {
		t.Fatal("read-only gate changed the form")
	}
	if err := os.Remove(file); err != nil {
		t.Fatal(err)
	}
	if e := checkIssueForm(root, "1.0.0"); e != nil {
		t.Fatal(e)
	}
}

func TestPinGuards(t *testing.T) {
	pin := modulePin{"example.org/sample", "v1.2.3", "h1:test"}
	mod := "module local.test\n\ngo 1.27\n\nrequire example.org/sample v1.2.3\n"
	sum := "example.org/sample v1.2.3 h1:test\n"
	for _, tc := range []struct {
		name, mod, sum string
		ok             bool
	}{
		{"clean", mod, sum, true},
		{"crlf", mod, strings.ReplaceAll(sum, "\n", "\r\n"), true},
		{"wrong version", strings.ReplaceAll(mod, "v1.2.3", "v1.2.4"), sum, false},
		{"indirect", strings.TrimSpace(mod) + " // indirect\n", sum, false},
		{"replacement", mod + "replace example.org/sample => ../other\n", sum, false},
		{"exclude", mod + "exclude example.org/sample v1.2.3\n", sum, false},
		{"wrong sum", mod, strings.ReplaceAll(sum, "test", "other"), false},
		{"duplicate checksum", mod, sum + sum, false},
		{"missing checksum", mod, "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			for n, body := range map[string]string{"go.mod": tc.mod, "go.sum": tc.sum} {
				if err := os.WriteFile(filepath.Join(dir, n), []byte(body), 0600); err != nil {
					t.Fatal(err)
				}
			}
			if err := checkModules(dir, []modulePin{pin}); (err == nil) != tc.ok {
				t.Fatalf("ok=%t err=%v", tc.ok, err)
			}
		})
	}
}
