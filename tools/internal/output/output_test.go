package output

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestRollbackAfterPartialWrite(t *testing.T) {
	root := t.TempDir()
	a := filepath.Join(root, "a")
	if err := os.WriteFile(a, []byte("original"), 0644); err != nil {
		t.Fatal(err)
	}
	files := []File{{Name: "a", Data: []byte("new")}, {Name: "b"}, {Name: "c"}}
	stop := errors.New("interrupted")
	err := apply(root, files, false, func(from, to string) error {
		if filepath.Base(to) == "c" {
			return stop
		}
		return os.Rename(from, to)
	})
	if !errors.Is(err, stop) {
		t.Fatal(err)
	}
	got, e := os.ReadFile(a)
	names, _ := os.ReadDir(root)
	if e != nil || string(got) != "original" || len(names) != 1 {
		t.Fatalf("rollback: %q %v %v", got, names, e)
	}
}
