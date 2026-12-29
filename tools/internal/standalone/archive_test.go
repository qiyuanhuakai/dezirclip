package standalone

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/qiyuanhuakai/dezirclip/tools/internal/artifact"
)

func TestArchiveMembership(t *testing.T) {
	for _, osname := range []string{"windows", "linux"} {
		t.Run(osname, func(t *testing.T) {
			target := artifact.Target{OS: osname, CPU: "aarch64"}
			files := map[string][]byte{"dzc" + target.Exe(): []byte("test executable"), report: []byte("{}")}
			for _, n := range documents {
				files[n] = []byte("content")
			}
			create := func(input map[string][]byte) []byte {
				b, err := pack(input, osname == "windows")
				if err != nil {
					t.Fatal(err)
				}
				return b
			}
			data := create(files)
			if !bytes.Equal(data, create(files)) {
				t.Fatal("unstable archive")
			}
			got, err := unpack(data, target)
			if err != nil || !maps.EqualFunc(got, files, bytes.Equal) {
				t.Fatal("roundtrip", err)
			}
			if _, err := unpack(data[:len(data)-4], target); err == nil {
				t.Fatal("truncated archive accepted")
			}
			for _, n := range []string{"../entry", "/entry", "entry:stream", `..\entry`, "integrations/old.py", "python.exe", "requirements.txt", "node", "extra"} {
				test := maps.Clone(files)
				delete(test, "skills/dezirclip-theme/assets/forest.theme.json")
				test[n] = []byte("payload")
				if _, err := unpack(create(test), target); err == nil {
					t.Fatalf("accepted %s", n)
				}
			}
			if _, err := unpack(links(t, osname), target); err == nil {
				t.Fatal("accepted link")
			}
		})
	}
}

func links(t *testing.T, osname string) []byte {
	var buf bytes.Buffer
	if osname == "windows" {
		w := zip.NewWriter(&buf)
		for _, n := range append([]string{"dzc.exe", report}, documents...) {
			h := &zip.FileHeader{Name: n}
			h.SetMode(mode(n))
			if n == "LICENSE" {
				h.SetMode(os.ModeSymlink | 0644)
			}
			f, err := w.CreateHeader(h)
			if err != nil {
				t.Fatal(err)
			}
			if _, err = f.Write([]byte("file")); err != nil {
				t.Fatal(err)
			}
		}
		if err := w.Close(); err != nil {
			t.Fatal(err)
		}
	} else {
		z := gzip.NewWriter(&buf)
		w := tar.NewWriter(z)
		if err := w.WriteHeader(&tar.Header{Name: "LICENSE", Typeflag: tar.TypeLink, Linkname: "../target", Mode: 0644}); err != nil {
			t.Fatal(err)
		}
		if err := w.Close(); err != nil {
			t.Fatal(err)
		}
		if err := z.Close(); err != nil {
			t.Fatal(err)
		}
	}
	return buf.Bytes()
}

func TestChecksumAndLinks(t *testing.T) {
	dir := t.TempDir()
	data := []byte("test")
	target := artifact.Target{OS: "windows", CPU: "x86_64"}
	name := archiveName(target, "0.5.0-rc.1")
	file := filepath.Join(dir, name)
	if err := os.WriteFile(file, data, 0600); err != nil {
		t.Fatal(err)
	}
	check := func() error { return Verify(dir, "0.5.0-rc.1", file, "", true) }
	if check() == nil {
		t.Fatal("missing checksum")
	}
	for _, sum := range [][]byte{checksum(data, "other.zip"), checksum([]byte("other"), name)} {
		if err := os.WriteFile(file+".sha256", sum, 0600); err != nil {
			t.Fatal(err)
		}
		if err := check(); err == nil || !strings.Contains(err.Error(), "checksum") {
			t.Fatal(err)
		}
	}
	got := string(document("README.md", "0.5.0-rc.1", []byte("[use](./cli.md#usage) [source](../Cargo.toml)")))
	if got != "[use](docs/cli.md#usage) [source](https://github.com/qiyuanhuakai/dezirclip/blob/v0.5.0-rc.1/Cargo.toml)" {
		t.Fatal(got)
	}
	if err := os.Symlink(file, file+".link"); err == nil {
		if _, err := limited(file+".link", 1024); err == nil {
			t.Fatal("followed package input symlink")
		}
	}
}

func TestCompleteSkills(t *testing.T) {
	for _, skill := range []string{"dzc-cli", "dezirclip-theme"} {
		dir := filepath.Join("..", "..", "..", "skills", skill)
		if err := filepath.Walk(dir, func(p string, info os.FileInfo, err error) error {
			if err != nil {
				return err
			}
			if info.Mode().IsRegular() && !strings.HasPrefix(info.Name(), ".") {
				rel, err := filepath.Rel(dir, p)
				if err != nil {
					return err
				}
				name := "skills/" + skill + "/" + filepath.ToSlash(rel)
				if !slices.Contains(documents, name) {
					t.Errorf("unlisted skill file %s", name)
				}
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	}
}
