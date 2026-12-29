package appimage

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/qiyuanhuakai/dezirclip/tools/internal/signing"
)

// These are dependency snapshots, not build inputs for any first-party
// binary. Pin both containers and the unmodified Type 2 runtime separately.
// The distribution layer-shell has no AppDir-specific RUNPATH.
const snapshot = "0.4.4"

type snapshotSpec struct {
	arch, debArch, imageSHA, debSHA, runtimeSHA string
	offset                                      int
}

var snapshots = map[string]snapshotSpec{
	"linux-x86_64": {"amd64", "amd64",
		"dd5a14d4f951b8d82d0686eca375fbbd1d5caff9b19069663b92bd538f49ae83",
		"976707ecd32c2cf8e61afe0c1602c45fe78985ac41893bbd2411ea4c0289a4ff",
		"617aa77314d57c8b8e4fae9c3f0b35af7b30d5529cb69e98f64f92510ed98a46", 944632},
	"linux-aarch64": {"aarch64", "arm64",
		"2b637a9bc23e50f3eb9fd852cb82e893ee397db5c599ddff2393722d5f19fb25",
		"5f223c335158d63e885739621b4ccd6492615cde94f3f07ec957c26d2a077aac",
		"9a72a744d221576c9347ec074243acc5c3c7568896b12714e0e82e9f0bf47900", 936456},
}

const libraries = `libblkid.so.1 libbrotlicommon.so.1 libbrotlidec.so.1 libbsd.so.0 libcairo-gobject.so.2
libcairo-script-interpreter.so.2 libcairo.so.2 libcap.so.2 libdatrie.so.1 libdbus-1.so.3 libdeflate.so.0
libepoxy.so.0 libffi.so.8 libgcrypt.so.20 libgdk_pixbuf-2.0.so.0 libgio-2.0.so.0 libglib-2.0.so.0
libgmodule-2.0.so.0 libgobject-2.0.so.0 libgraphene-1.0.so.0 libgraphite2.so.3 libgtk-4.so.1
libjbig.so.0 libjpeg.so.8 liblz4.so.1 liblzma.so.5 liblzo2.so.2 libmd.so.0 libmount.so.1
libpango-1.0.so.0 libpangocairo-1.0.so.0 libpangoft2-1.0.so.0 libpcre2-8.so.0 libpixman-1.so.0
libpng16.so.16 libselinux.so.1 libsystemd.so.0 libthai.so.0 libtiff.so.5 libvulkan.so.1
libwayland-client.so.0 libwayland-cursor.so.0 libwayland-egl.so.1 libwebp.so.7 libXau.so.6
libxcb-render.so.0 libxcb-shm.so.0 libXcursor.so.1 libXdamage.so.1 libXdmcp.so.6 libXext.so.6
libXfixes.so.3 libXinerama.so.1 libXi.so.6 libxkbcommon.so.0 libXrandr.so.2 libXrender.so.1 libzstd.so.1`
const layerDir = "usr/lib/DezirClip-MyGo/"
const layerLib = "libgtk4-layer-shell.so.0"
const layerLicense = "gtk4-layer-shell.LICENSE"
const schemas = "usr/share/glib-2.0/schemas/gschemas.compiled"

func fetch(ctx context.Context, source, name string, limit int64) ([]byte, error) {
	var r io.ReadCloser
	if source != "" {
		f, err := os.Open(filepath.Join(source, name))
		if err != nil {
			return nil, err
		}
		r = f
	} else {
		client := http.Client{Timeout: 5 * time.Minute, CheckRedirect: func(req *http.Request, prev []*http.Request) error {
			if req.URL.Scheme != "https" || len(prev) > 6 {
				return errors.New("unsafe release redirect")
			}
			return nil
		}}
		req, err := http.NewRequestWithContext(ctx, "GET", Download+"v"+snapshot+"/"+name, nil)
		if err != nil {
			return nil, err
		}
		resp, err := client.Do(req)
		if err != nil {
			return nil, err
		}
		if resp.StatusCode != http.StatusOK {
			resp.Body.Close()
			return nil, fmt.Errorf("%s: HTTP %d", name, resp.StatusCode)
		}
		r = resp.Body
	}
	defer r.Close()
	b, err := io.ReadAll(io.LimitReader(r, limit+1))
	if int64(len(b)) > limit {
		return nil, errors.New("oversized GTK snapshot")
	}
	return b, err
}

func acquire(ctx context.Context, dir, source, name, digest string, key signing.Key) (string, error) {
	src, err := fetch(ctx, source, name, 36<<20)
	if err != nil {
		return "", err
	}
	if fmt.Sprintf("%x", sha256.Sum256(src)) != digest {
		return "", fmt.Errorf("%s: unexpected SHA-256", name)
	}
	sig, err := fetch(ctx, source, name+".sig", 2048)
	if err != nil {
		return "", err
	}
	f := filepath.Join(dir, name)
	if err = os.WriteFile(f, src, 0600); err != nil {
		return "", err
	}
	if err = os.WriteFile(f+".sig", sig, 0600); err != nil {
		return "", err
	}
	return f, key.VerifyFile(f, snapshot)
}

func copyDependency(tree, from, stage, to string, machine uint16) error {
	path := filepath.Join(tree, from)
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("unexpected GTK snapshot member %s", from)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if strings.Contains(from, ".so.") && (len(b) < 64 || string(b[:6]) != "\x7fELF\x02\x01" || binary.LittleEndian.Uint16(b[16:]) != 3 || binary.LittleEndian.Uint16(b[18:]) != machine) {
		return fmt.Errorf("%s: incompatible library", from)
	}
	dest := filepath.Join(stage, to)
	if err = os.MkdirAll(filepath.Dir(dest), 0755); err != nil {
		return err
	}
	return os.WriteFile(dest, b, 0644)
}

func (s snapshotSpec) extract(ctx context.Context, work, stage, source string, k signing.Key) error {
	prefix := "DezirClip-MyGo_" + snapshot + "_"
	image, err := acquire(ctx, work, source, prefix+s.arch+".AppImage", s.imageSHA, k)
	if err != nil {
		return err
	}
	deb, err := acquire(ctx, work, source, prefix+s.debArch+".deb", s.debSHA, k)
	if err != nil {
		return err
	}
	meta, err := Metadata(filepath.Base(image), "v"+snapshot)
	if err != nil {
		return err
	}
	f, err := os.Open(image)
	if err != nil {
		return err
	}
	rt := make([]byte, s.offset)
	_, err = io.ReadFull(f, rt)
	f.Close()
	if err != nil {
		return err
	}
	pos, err := section(rt, meta.Machine)
	if err != nil {
		return err
	}
	clear(rt[pos : pos+1024])
	if fmt.Sprintf("%x", sha256.Sum256(rt)) != s.runtimeSHA {
		return errors.New("wrong Type 2 runtime")
	}
	if err = os.WriteFile(filepath.Join(stage, "runtime"), rt, 0755); err != nil {
		return err
	}

	tree, dist := filepath.Join(work, "appdir"), filepath.Join(work, "dist")
	args := []string{"-no-xattrs", "-no-wildcards", "-d", tree, "-o", strconv.Itoa(s.offset), image, "usr/share/doc", schemas, layerDir + layerLib}
	for _, name := range strings.Fields(libraries) {
		args = append(args, "usr/lib/"+name)
	}
	for _, cmd := range []*exec.Cmd{exec.CommandContext(ctx, "unsquashfs", args...), exec.CommandContext(ctx, "dpkg-deb", "-x", deb, dist)} {
		if out, err := cmd.CombinedOutput(); err != nil {
			return fmt.Errorf("extract GTK runtime: %s: %w", out, err)
		}
	}
	for _, name := range []string{layerLicense, layerLib} {
		if err = copyDependency(dist, layerDir+name, stage, "layer-shell/"+name, meta.Machine); err != nil {
			return err
		}
	}
	for _, name := range strings.Fields(libraries + " " + "DezirClip-MyGo/" + layerLib) {
		path := "usr/lib/" + name
		if err = copyDependency(tree, path, stage, "appdir/"+path, meta.Machine); err != nil {
			return err
		}
	}
	if err = copyDependency(tree, schemas, stage, "appdir/"+schemas, meta.Machine); err != nil {
		return err
	}
	return filepath.WalkDir(filepath.Join(tree, "usr/share/doc"), func(path string, d fs.DirEntry, e error) error {
		if e != nil || d.IsDir() {
			return e
		}
		if d.Name() != "copyright" && d.Name() != "version" {
			return fmt.Errorf("unexpected GTK notice %s", d.Name())
		}
		name, err := filepath.Rel(tree, path)
		if err != nil {
			return err
		}
		return copyDependency(tree, name, stage, "appdir/"+name, meta.Machine)
	})
}

// SDK never executes an old application or trusts an expanded build cache.
func SDK(root string, args []string) error {
	flags := flag.NewFlagSet("appimage sdk", flag.ContinueOnError)
	var target, out, source string
	flags.StringVar(&target, "target", "", "linux-x86_64 or linux-aarch64")
	flags.StringVar(&out, "out", "", "new directory")
	flags.StringVar(&source, "source", "", "optional offline release files")
	if err := flags.Parse(args); err != nil {
		return err
	}
	s, ok := snapshots[target]
	if !ok || out == "" || flags.NArg() != 0 {
		return errors.New("appimage sdk --target linux-ARCH --out NEW_DIR [--source SIGNED_SNAPSHOT_DIR]")
	}
	if _, err := os.Lstat(out); !os.IsNotExist(err) {
		return errors.New("SDK output must not already exist")
	}
	cfg, err := signing.Config(root)
	if err != nil {
		return err
	}
	k, err := signing.Public(cfg)
	if err != nil {
		return err
	}
	parent := filepath.Dir(out)
	if err = os.MkdirAll(parent, 0755); err != nil {
		return err
	}
	work, err := os.MkdirTemp(parent, ".gtk-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(work)
	stage := filepath.Join(work, "sdk")
	if err = os.Mkdir(stage, 0755); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Minute)
	defer cancel()
	if err = s.extract(ctx, work, stage, source, k); err != nil {
		return err
	}
	return os.Rename(stage, out)
}
