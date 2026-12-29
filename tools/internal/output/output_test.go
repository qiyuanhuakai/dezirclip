package output

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestExecutableOutput(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows does not store POSIX execute bits")
	}
	root := t.TempDir()
	file := File{Name: "desktop", Data: []byte("same"), Executable: true}
	if err := os.WriteFile(filepath.Join(root, file.Name), file.Data, 0644); err != nil {
		t.Fatal(err)
	}
	if err := Apply(root, []File{file}, true); err == nil {
		t.Fatal("accepted a nonexecutable program")
	}
	if err := Apply(root, []File{file}, false); err != nil {
		t.Fatal(err)
	}
	if err := Apply(root, []File{file}, true); err != nil {
		t.Fatal(err)
	}
}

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
