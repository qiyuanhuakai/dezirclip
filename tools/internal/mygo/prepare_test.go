package mygo

import (
	"os"
	"path/filepath"
	"testing"
)

func TestPinnedInputs(t *testing.T) {
	_, p, e := review("../../..")
	if e != nil {
		t.Fatal(e)
	}
	total := 0
	for _, f := range p.Files {
		total += len(f.Edits)
	}
	if total != 48 || len(p.Files) != 17 {
		t.Fatal("recheck the toolkit patch inventory", total, len(p.Files))
	}
}
func TestIsolatedCopy(t *testing.T) {
	source := t.TempDir()
	path := filepath.Join(source, "window.go")
	if e := os.WriteFile(path, []byte("left right"), 0444); e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { os.Chmod(path, 0644) })
	c := change{Path: "window.go", Input: digest([]byte("left right")), Output: digest([]byte("new right")), Edits: []replacement{{"left", "new"}}}
	out := filepath.Join(t.TempDir(), "space 中文")
	p := plan{Files: []change{c}}
	if _, e := patchCopy("", source, out, p); e != nil {
		t.Fatal(e)
	}
	if _, e := patchCopy("", source, out, p); e == nil {
		t.Fatal("accepted an existing destination")
	}
	if b, e := os.ReadFile(path); e != nil || string(b) != "left right" {
		t.Fatal("source changed", e)
	}
	if b, e := os.ReadFile(filepath.Join(out, "window.go")); e != nil || string(b) != "new right" {
		t.Fatal("output mismatch", e)
	}
	if _, e := c.apply([]byte("new upstream")); e == nil {
		t.Fatal("unchecked upstream")
	}
	for _, bad := range []string{"left left", "right"} {
		c.Input = digest([]byte(bad))
		if _, e := c.apply([]byte(bad)); e == nil {
			t.Fatal("unexpected hit count")
		}
	}
	c.Input = digest([]byte("left"))
	if _, e := c.apply([]byte("left")); e == nil {
		t.Fatal("unchecked output")
	}
}

func TestRemovePrivateTreeOnly(t *testing.T) {
	parent := t.TempDir()
	source := filepath.Join(parent, "upstream")
	if err := os.WriteFile(source, []byte("fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	work, err := os.MkdirTemp(parent, ".mygo-build-")
	if err != nil {
		t.Fatal(err)
	}
	tmp := Prepared{work: work, Upstream: source}
	for range 2 {
		if err = tmp.Close(); err != nil {
			t.Fatal(err)
		}
	}
	if _, err = os.Stat(work); !os.IsNotExist(err) {
		t.Fatal("private copy survived")
	}
	if _, err = os.Stat(source); err != nil {
		t.Fatal(err)
	}
}
