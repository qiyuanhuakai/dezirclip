package version

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const registry = "[[package]]\nname = \"local\"\nversion = \"9.9.0\"\nsource = \"registry+unrelated\"\n"

func fixture(t *testing.T) string {
	t.Helper()
	root := filepath.Join(t.TempDir(), "测试 tree")
	for name, data := range map[string]string{
		"Cargo.toml":              "[workspace]\nmembers = [\"crates/local\"]\n[workspace.package]\nversion = \"0.4.4\" # keep\n[workspace.metadata]\nversion = \"9.9.0\"\n",
		"crates/local/Cargo.toml": "[package]\nname = \"local\"\nversion.workspace = true\n",
		"Cargo.lock":              registry + "[[package]]\nname = \"local\"\nversion = \"0.4.4\"\n",
		"packaging/desktop.json":  `{"nested":{"version":"0.4.4"}, "version": "0.4.4"}`,
		"docs/releases/v0.4.4.md": "notes",
	} {
		path := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(data), 0644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}
func contents(t *testing.T, root, name string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(root, name))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}
func TestSequence(t *testing.T) {
	root := fixture(t)
	path := filepath.Join(root, "Cargo.toml")
	before, _ := os.Stat(path)
	if _, err := Run(root, "v0.4.4", false); err != nil {
		t.Fatal(err)
	}
	for _, v := range []string{"0.4.4", "0.4.3", "0.4.4+only", "00.5.0", "0.5.0-rc.01", "vv0.5.0", "1.2", "v1.0.0\n"} {
		if _, err := Run(root, v, true); err == nil {
			t.Fatal(v)
		}
	}
	after, _ := os.Stat(path)
	if !before.ModTime().Equal(after.ModTime()) {
		t.Fatal("unexpected write")
	}
	for _, v := range []string{"0.5.0-rc.1", "0.5.0-rc.2", "0.5.0-rc.10", "0.5.0", "1.0.0"} {
		if _, err := Run(root, "v"+v, true); err != nil {
			t.Fatal(err)
		}
		if got, err := Run(root, "", false); err != nil || got.Version != v {
			t.Fatal(got, err)
		}
		if _, err := Run(root, v, false); err == nil {
			t.Fatal("missing notes")
		}
		if !strings.HasPrefix(contents(t, root, "Cargo.lock"), registry) || !strings.Contains(contents(t, root, "packaging/desktop.json"), `"nested":{"version":"0.4.4"}`) {
			t.Fatal("unrelated change")
		}
	}
}
func TestPreflight(t *testing.T) {
	if _, err := editJSON([]byte(`{"version":"0.4.4","version":"0.4.4"}`), "0.4.4", "0.5.0"); err == nil {
		t.Fatal("duplicate version accepted")
	}
	for f, bad := range map[string]string{"Cargo.lock": registry, "Cargo.toml": "[workspace]", "crates/local/Cargo.toml": "[package]\nname=\"local\"", "packaging/desktop.json": `{"version":"0.4.3"}`} {
		root := fixture(t)
		if err := os.WriteFile(filepath.Join(root, f), []byte(bad), 0644); err != nil {
			t.Fatal(err)
		}
		before := contents(t, root, "Cargo.toml")
		for _, set := range []bool{false, true} {
			tag := ""
			if set {
				tag = "v0.5.0"
			}
			if _, err := Run(root, tag, set); err == nil {
				t.Fatal(f)
			}
		}
		if before != contents(t, root, "Cargo.toml") {
			t.Fatal(f)
		}
	}
}
func TestMappings(t *testing.T) {
	for _, want := range []Result{
		{"0.3.0-rc1", "0.3.0-rc1", "0.3.0", "0.rc1"},
		{"0.5.0-rc.1", "0.5.0~rc.1", "0.5.0", "0.rc.1"},
		{"1.0.0+abc.1", "1.0.0+abc.1", "1.0.0", "1"},
	} {
		if got, err := Parse(want.Version); err != nil || got != want {
			t.Fatal(got, err)
		}
	}
}
