package bundle

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/MoeForge/moego/regexp"
	"github.com/qiyuanhuakai/dezirclip/tools/internal/artifact"
)

const (
	nsisURL     = "https://downloads.sourceforge.net/project/nsis/NSIS%203/3.11/nsis-3.11.zip"
	nsisSum     = "c7d27f780ddb6cffb4730138cd1591e841f4b7edb155856901cdf5f214394fa1"
	compilerSum = "f497e92deb9f179f7b8f7553fcb3bd04f511bb2949e5e4a2aee80a10f7b20431"
)

func (j job) compiler() (string, error) {
	var data []byte
	var err error
	if j.nsis != "" {
		data, err = file(j.nsis)
	} else {
		ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
		defer cancel()
		req, e := http.NewRequestWithContext(ctx, "GET", nsisURL, nil)
		if e != nil {
			return "", e
		}
		client := &http.Client{CheckRedirect: func(r *http.Request, via []*http.Request) error {
			if r.URL.Scheme != "https" || len(via) > 8 {
				return errors.New("invalid NSIS download redirect")
			}
			return nil
		}}
		resp, e := client.Do(req)
		if e != nil {
			return "", e
		}
		defer resp.Body.Close()
		if resp.StatusCode != 200 {
			return "", fmt.Errorf("NSIS download: HTTP %d", resp.StatusCode)
		}
		data, err = io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	}
	if err != nil {
		return "", err
	}
	if artifact.Hash(data) != nsisSum {
		return "", errors.New("expected the pinned NSIS 3.11 ZIP")
	}
	r, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return "", err
	}
	for _, member := range r.File {
		if member.FileInfo().IsDir() {
			continue
		}
		if !strings.HasPrefix(member.Name, "nsis-3.11/") || !fs.ValidPath(member.Name) || !filepath.IsLocal(member.Name) || !member.Mode().IsRegular() {
			return "", fmt.Errorf("invalid tool path %s", member.Name)
		}
		f, e := member.Open()
		if e != nil {
			return "", e
		}
		b, e := io.ReadAll(f)
		if e = errors.Join(e, f.Close()); e != nil {
			return "", e
		}
		if e = write(filepath.Join(j.work, member.Name), b, 0755); e != nil {
			return "", e
		}
	}
	compiler := filepath.Join(j.work, "nsis-3.11", "makensis.exe")
	sig, err := artifact.HashFile(compiler)
	if err != nil || sig != compilerSum {
		return "", errors.New("incorrect makensis digest")
	}
	out, err := run(j.work, nil, 15*time.Second, compiler, "/VERSION")
	if err != nil || strings.TrimSpace(string(out)) != "v3.11" {
		return "", fmt.Errorf("incorrect NSIS version: %v", err)
	}
	return compiler, nil
}

var safeMember = regexp.MustCompile(`^[A-Za-z0-9_./-]+$`)

func nsisLiteral(value string) string {
	return strings.NewReplacer("$", "$$", "\"", "$\\\"").Replace(value)
}
func (j job) installer() error {
	files, err := Members(j.stage)
	if err != nil {
		return err
	}
	var install, remove strings.Builder
	install.WriteRune('\ufeff')
	remove.WriteRune('\ufeff')
	var dirs []string
	for _, n := range files {
		if !safeMember.MatchString(n) {
			return fmt.Errorf("unsupported NSIS file name %q", n)
		}
		member := strings.ReplaceAll(n, "/", "\\")
		d := filepath.ToSlash(filepath.Dir(n))
		for p := d; p != "."; p = filepath.ToSlash(filepath.Dir(p)) {
			if !slices.Contains(dirs, p) {
				dirs = append(dirs, p)
			}
		}
		fmt.Fprintf(&install, "SetOutPath \"$INSTDIR\\%s\"\nFile \"%s\"\n", strings.ReplaceAll(d, "/", "\\"), nsisLiteral(filepath.Join(j.stage, n)))
		if n != "dzc-service.exe" {
			fmt.Fprintf(&remove, "!insertmacro RemoveMember \"%s\"\n", member)
		}
	}
	// A retry after a scanner blocked another file still needs the helper.
	if !slices.Contains(files, "dzc-service.exe") {
		return errors.New("installer missing system settings restoration helper")
	}
	remove.WriteString("!insertmacro RemoveMember \"dzc-service.exe\"\n")
	slices.Sort(dirs)
	for _, d := range slices.Backward(dirs) {
		fmt.Fprintf(&remove, "RMDir \"$INSTDIR\\%s\"\n", strings.ReplaceAll(d, "/", "\\"))
	}
	add, del := filepath.Join(j.work, "install.nsh"), filepath.Join(j.work, "remove.nsh")
	if err = write(add, []byte(install.String()), 0600); err != nil {
		return err
	}
	if err = write(del, []byte(remove.String()), 0600); err != nil {
		return err
	}
	compiler, err := j.compiler()
	if err != nil {
		return err
	}
	arch := "x64"
	flags := []string{compiler, "/V2", "/INPUTCHARSET", "UTF8", "/DMYGO_FAST_COMPRESSION"}
	if j.target.CPU == "aarch64" {
		arch = "arm64"
		flags = append(flags, "/DMYGO_ARM64")
	}
	if j.unicode {
		flags = append(flags, "/DINSTALL_FOLDER=DezirClip-MyGo-测试-Ω")
	}
	dest := filepath.Join(j.out, fmt.Sprintf("DezirClip-v%s-windows-%s-MyGo-setup.exe", j.v.Version, arch))
	flags = append(flags, "/DOUTPUT="+nsisLiteral(dest), "/DVERSION="+j.v.Version,
		"/DAPP_ICON="+nsisLiteral(filepath.Join(j.root, "packaging", "icons", "icon.ico")), "/DINSTALL_FILES="+add, "/DREMOVE_FILES="+del, filepath.Join(j.root, "scripts", "mygo-installer.nsi"))
	if _, err = run(j.root, nil, 6*time.Minute, flags...); err != nil {
		return err
	}
	return ExtractInstaller(dest, j.stage, filepath.Join(j.work, "check"))
}

// InstallerPayload reconstructs the product files from a signed installer for
// comparison with the on-disk installation, without running installer code.
func InstallerPayload(installer, work string) (string, error) {
	raw := filepath.Join(work, "archive")
	stage := filepath.Join(work, "payload")
	if err := os.MkdirAll(work, 0700); err != nil {
		return "", err
	}
	if _, err := run(work, nil, 2*time.Minute, sevenzip(), "x", "-y", "-o"+raw, installer); err != nil {
		return "", err
	}
	names, err := Members(raw)
	if err != nil {
		return "", err
	}
	for _, n := range names {
		if strings.HasPrefix(n, "$PLUGINSDIR/") || n == "uninstall.exe" {
			continue
		}
		if !safeMember.MatchString(n) {
			return "", fmt.Errorf("unexpected member: %s", n)
		}
		path := filepath.Join(stage, n)
		if err = os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			return "", err
		}
		if err = os.Rename(filepath.Join(raw, n), path); err != nil {
			return "", err
		}
	}
	return stage, nil
}

func ExtractInstaller(installer, stage, dir string) error {
	seven := sevenzip()
	if _, err := run(filepath.Dir(installer), nil, 2*time.Minute, seven, "x", "-y", "-o"+dir, installer); err != nil {
		return err
	}
	actual, err := Members(dir)
	if err != nil {
		return err
	}
	want, err := Members(stage)
	if err != nil {
		return err
	}
	for _, path := range actual {
		if strings.HasPrefix(path, "$PLUGINSDIR/") || path == "uninstall.exe" {
			continue
		}
		if !slices.Contains(want, path) {
			return fmt.Errorf("unexpected installed member %s", path)
		}
	}
	return Compare(stage, dir, false)
}
