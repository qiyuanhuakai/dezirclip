// Package output applies a validated generation plan. Check never creates
// directories, temporary files or output, even when an input is missing.
package output

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
)

type File struct {
	Name string
	Data []byte
	// Previous, when supplied, must still match the preflight read.
	Previous   []byte
	Text       bool
	Executable bool
}

type change struct {
	path, next, backup string
	existed            bool
}

func Apply(root string, files []File, check bool) error {
	return apply(root, files, check, os.Rename)
}

func stage(path string, data []byte, mode os.FileMode) (string, error) {
	f, err := os.CreateTemp(filepath.Dir(path), ".dzc-dev-*")
	if err != nil {
		return "", err
	}
	if _, err = f.Write(data); err == nil {
		err = f.Chmod(mode)
	}
	err = errors.Join(err, f.Close())
	if err != nil {
		return "", errors.Join(err, os.Remove(f.Name()))
	}
	return f.Name(), nil
}

func apply(root string, files []File, check bool, rename func(string, string) error) (err error) {
	var changes []*change
	var stale []string
	seen := map[string]bool{}
	defer func() {
		for _, c := range changes {
			for _, name := range []string{c.next, c.backup} {
				if name != "" {
					err = errors.Join(err, os.Remove(name))
				}
			}
		}
	}()
	for _, f := range files {
		name := filepath.Clean(f.Name)
		if !filepath.IsLocal(name) || seen[name] {
			return fmt.Errorf("invalid or duplicate output %q", name)
		}
		seen[name] = true
		path := filepath.Join(root, name)
		mode := os.FileMode(0644)
		var old []byte
		info, e := os.Lstat(path)
		if e == nil {
			if !info.Mode().IsRegular() {
				return fmt.Errorf("%s: not a regular file", name)
			}
			mode = info.Mode().Perm()
			if old, e = os.ReadFile(path); e != nil {
				return e
			}
		} else if !errors.Is(e, os.ErrNotExist) {
			return e
		}
		if f.Executable && runtime.GOOS != "windows" {
			mode |= 0111
		}
		if f.Previous != nil && (info == nil || !bytes.Equal(old, f.Previous)) {
			return fmt.Errorf("%s changed during preflight", name)
		}
		if info != nil && mode == info.Mode().Perm() && (bytes.Equal(old, f.Data) || f.Text && bytes.Equal(bytes.ReplaceAll(old, []byte("\r\n"), []byte("\n")), f.Data)) {
			continue
		}
		if check {
			stale = append(stale, filepath.ToSlash(name))
			continue
		}
		if e := os.MkdirAll(filepath.Dir(path), 0755); e != nil {
			return e
		}
		c := &change{path: path, existed: info != nil}
		changes = append(changes, c)
		if c.next, e = stage(path, f.Data, mode); e != nil {
			return e
		}
		if c.existed {
			if c.backup, e = stage(path, old, info.Mode().Perm()); e != nil {
				return e
			}
		}
	}
	if len(stale) > 0 {
		return fmt.Errorf("missing or stale: %s", strings.Join(stale, ", "))
	}
	for i, c := range changes {
		if e := rename(c.next, c.path); e != nil {
			for _, done := range slices.Backward(changes[:i]) {
				if !done.existed {
					e = errors.Join(e, os.Remove(done.path))
					continue
				}
				if restore := os.Rename(done.backup, done.path); restore != nil {
					e = errors.Join(e, fmt.Errorf("restore %s from retained backup %s: %w", done.path, done.backup, restore))
				}
				done.backup = ""
			}
			return e
		}
		c.next = ""
	}
	return nil
}
