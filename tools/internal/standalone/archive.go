// Package standalone builds the independent CLI distribution. The support-file
// list is closed so that tool caches, scripts and interpreters cannot leak in.
package standalone

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/MoeForge/moego/json"
	"github.com/MoeForge/moego/regexp"
	"github.com/qiyuanhuakai/dezirclip/tools/internal/artifact"
	"github.com/qiyuanhuakai/dezirclip/tools/internal/output"
)

const (
	maxArchive  = 128 << 20
	maxProgram  = 192 << 20
	maxDocument = 2 << 20
	report      = "COMPATIBILITY.json"
)

var documents = []string{
	"LICENSE", "README.md", "docs/cli.md", "docs/dzc-standalone.md", "docs/data-safety.md", "docs/THEMES.md", "docs/LINUX_INSTALL.md",
	"integrations/README.md", "integrations/shell/dzc.bash", "integrations/shell/dzc.fish", "integrations/shell/dzc.nu", "integrations/shell/dzc.ps1", "integrations/shell/dzc.zsh",
	"skills/dzc-cli/SKILL.md", "skills/dzc-cli/README.md", "skills/dzc-cli/install.ps1", "skills/dzc-cli/install.sh",
	"skills/dzc-cli/examples/bulk-tag.md", "skills/dzc-cli/examples/export-encrypted.md", "skills/dzc-cli/examples/fzf-pick.md",
	"skills/dzc-cli/examples/search-and-add.md", "skills/dzc-cli/examples/watch-trigger.md", "skills/dezirclip-theme/SKILL.md", "skills/dezirclip-theme/assets/forest.theme.json",
}

var relativeLink = regexp.MustCompile(`\]\((\.\.?/[^)#\s]+)(#[^)]*)?\)`)

func document(name, version string, b []byte) []byte {
	if !strings.HasSuffix(name, ".md") {
		return b
	}
	base := path.Dir(name)
	if name == "README.md" {
		base = "docs"
	}
	return relativeLink.ReplaceAllFunc(b, func(link []byte) []byte {
		m := relativeLink.FindSubmatch(link)
		target := path.Join(base, string(m[1]))
		dest := "https://github.com/qiyuanhuakai/dezirclip/blob/v" + version + "/" + target
		if target != "README.md" && slices.Contains(documents, target) {
			if rel, err := filepath.Rel(path.Dir(name), target); err == nil {
				dest = filepath.ToSlash(rel)
			}
		}
		return []byte("](" + dest + string(m[2]) + ")")
	})
}

func limited(name string, limit int64) ([]byte, error) {
	info, err := os.Lstat(name)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() < 1 || info.Size() > limit {
		return nil, fmt.Errorf("invalid distribution input %s", name)
	}
	return os.ReadFile(name)
}

func manifest(root, version string, t artifact.Target, program []byte) (map[string][]byte, error) {
	compat, err := artifact.Standalone(program, t)
	if err != nil {
		return nil, err
	}
	encoded, err := json.MarshalIndent(compat, "", "  ")
	if err != nil {
		return nil, err
	}
	files := map[string][]byte{"dzc" + t.Exe(): program, report: append(encoded, '\n')}
	for _, name := range documents {
		src := name
		if name == "README.md" {
			src = "docs/dzc-standalone.md"
		}
		data, err := limited(filepath.Join(root, src), maxDocument)
		if err != nil {
			return nil, err
		}
		data = bytes.ReplaceAll(data, []byte("\r\n"), []byte("\n"))
		files[name] = document(name, version, data)
	}
	return files, nil
}

func archiveName(t artifact.Target, version string) string {
	ext := ".tar.gz"
	if t.OS == "windows" {
		ext = ".zip"
	}
	return "dzc-" + version + "-" + t.String() + ext
}

func mode(name string) fs.FileMode {
	if name == "dzc" || name == "dzc.exe" {
		return 0755
	}
	return 0644
}

func pack(files map[string][]byte, windows bool) ([]byte, error) {
	var buf bytes.Buffer
	var names []string
	for n := range files {
		names = append(names, n)
	}
	slices.Sort(names)
	if windows {
		w := zip.NewWriter(&buf)
		for _, n := range names {
			h := &zip.FileHeader{Name: n, Method: zip.Deflate}
			h.SetMode(mode(n))
			member, err := w.CreateHeader(h)
			if err != nil {
				return nil, err
			}
			if _, err = member.Write(files[n]); err != nil {
				return nil, err
			}
		}
		if err := w.Close(); err != nil {
			return nil, err
		}
	} else {
		z := gzip.NewWriter(&buf)
		w := tar.NewWriter(z)
		for _, n := range names {
			h := &tar.Header{Name: n, Mode: int64(mode(n)), Typeflag: tar.TypeReg, Size: int64(len(files[n])), Format: tar.FormatUSTAR}
			if err := w.WriteHeader(h); err != nil {
				return nil, err
			}
			if _, err := w.Write(files[n]); err != nil {
				return nil, err
			}
		}
		if err := w.Close(); err != nil {
			return nil, err
		}
		if err := z.Close(); err != nil {
			return nil, err
		}
	}
	return buf.Bytes(), nil
}

// Read only exact file names and modes. No archive-supplied path is ever
// passed to a filesystem operation, even when the archive is valid.
func unpack(data []byte, t artifact.Target) (map[string][]byte, error) {
	program := "dzc" + t.Exe()
	files := map[string][]byte{}
	member := func(name string, perm fs.FileMode, size uint64, r io.Reader) error {
		if name != program && name != report && !slices.Contains(documents, name) {
			return fmt.Errorf("unexpected member %q", name)
		}
		if _, ok := files[name]; ok {
			return fmt.Errorf("duplicate member %q", name)
		}
		if perm != mode(name) {
			return fmt.Errorf("wrong mode for %s", name)
		}
		limit := uint64(maxDocument)
		if name == program {
			limit = maxProgram
		}
		if size == 0 || size > limit {
			return fmt.Errorf("invalid size for %s", name)
		}
		b, err := io.ReadAll(io.LimitReader(r, int64(size)+1))
		if err != nil {
			return err
		}
		if uint64(len(b)) != size {
			return fmt.Errorf("member length mismatch for %s", name)
		}
		files[name] = b
		return nil
	}
	r := bytes.NewReader(data)
	if t.OS == "windows" {
		z, err := zip.NewReader(r, int64(len(data)))
		if err != nil {
			return nil, err
		}
		if len(z.File) != len(documents)+2 {
			return nil, errors.New("unexpected ZIP member count")
		}
		for _, m := range z.File {
			stream, err := m.Open()
			if err != nil {
				return nil, err
			}
			err = errors.Join(member(m.Name, m.Mode(), m.UncompressedSize64, stream), stream.Close())
			if err != nil {
				return nil, err
			}
		}
	} else {
		z, err := gzip.NewReader(r)
		if err != nil {
			return nil, err
		}
		defer z.Close()
		z.Multistream(false)
		a := tar.NewReader(io.LimitReader(z, maxProgram+int64(len(documents)+2)*maxDocument))
		for {
			h, err := a.Next()
			if err == io.EOF {
				break
			}
			if err != nil {
				return nil, err
			}
			if h.Typeflag != tar.TypeReg || h.Linkname != "" || h.Mode > 0777 || h.Uid != 0 || h.Gid != 0 || len(h.PAXRecords) > 0 {
				return nil, fmt.Errorf("unexpected archive attributes for %q", h.Name)
			}
			if err = member(h.Name, fs.FileMode(h.Mode), uint64(h.Size), a); err != nil {
				return nil, err
			}
		}
		if n, err := z.Read(make([]byte, 1)); n != 0 || err != io.EOF || r.Len() != 0 {
			return nil, errors.New("invalid tar checksum or trailing gzip payload")
		}
	}
	if len(files) != len(documents)+2 {
		return nil, errors.New("incomplete CLI archive")
	}
	return files, nil
}

func checksum(data []byte, name string) []byte {
	return []byte(artifact.Hash(data) + "  " + name + "\n")
}

func Package(root, version, binary, dir, revision string, t artifact.Target) (string, error) {
	program, err := limited(binary, maxProgram)
	if err != nil {
		return "", err
	}
	if revision != "" {
		if err := artifact.CheckRevision(program, revision); err != nil {
			return "", err
		}
	}
	files, err := manifest(root, version, t, program)
	if err != nil {
		return "", err
	}
	data, err := pack(files, t.OS == "windows")
	if err != nil {
		return "", err
	}
	name := archiveName(t, version)
	if err := output.Apply(dir, []output.File{{Name: name, Data: data}, {Name: name + ".sha256", Data: checksum(data, name)}}, false); err != nil {
		return "", err
	}
	return filepath.Join(dir, name), nil
}

// Verify first authenticates every support file against this checkout and
// recomputes the compatibility report. Native smoke runs use a private profile.
func Verify(root, version, archive, revision string, static bool) error {
	var t artifact.Target
	for _, s := range []string{"linux-x86_64", "linux-aarch64", "windows-x86_64", "windows-aarch64"} {
		candidate, _ := artifact.Parse(s)
		if filepath.Base(archive) == archiveName(candidate, version) {
			t = candidate
			break
		}
	}
	if t.OS == "" {
		return errors.New("expected a CLI archive for the current version and architecture")
	}
	data, err := limited(archive, maxArchive)
	if err != nil {
		return err
	}
	sum, err := limited(archive+".sha256", 1024)
	if err != nil {
		return err
	}
	if !bytes.Equal(sum, checksum(data, filepath.Base(archive))) {
		return errors.New("archive checksum mismatch")
	}
	files, err := unpack(data, t)
	if err != nil {
		return err
	}
	program := files["dzc"+t.Exe()]
	if revision != "" {
		if err := artifact.CheckRevision(program, revision); err != nil {
			return err
		}
	}
	want, err := manifest(root, version, t, program)
	if err != nil {
		return err
	}
	for name, data := range want {
		if !bytes.Equal(data, files[name]) {
			return fmt.Errorf("wrong CLI package member %q", name)
		}
	}
	if static {
		return nil
	}
	if !t.Native() {
		return errors.New("cannot run foreign binary, use --static-only for inspection")
	}
	tmp, err := os.MkdirTemp("", "dzc verification-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	binary := filepath.Join(tmp, "dzc"+t.Exe())
	if err := os.WriteFile(binary, program, 0755); err != nil {
		return err
	}
	return Smoke(root, binary, version, revision, t)
}

// SkillFiles is the reviewed allowlist shared by desktop and CLI packages.
func SkillFiles() []string {
	var files []string
	for _, name := range documents {
		if strings.HasPrefix(name, "skills/") {
			files = append(files, name)
		}
	}
	return files
}
