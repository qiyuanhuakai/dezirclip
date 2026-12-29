package bundle

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"text/template"
	"time"

	"github.com/MoeForge/moego/json"
	"github.com/qiyuanhuakai/dezirclip/tools/internal/appimage"
	"github.com/qiyuanhuakai/dezirclip/tools/internal/artifact"
	"github.com/qiyuanhuakai/dezirclip/tools/internal/version"
)

func templateFile(root, templateName, name string, values any) error {
	t, err := template.ParseFiles(filepath.Join(root, "packaging", "linux", templateName))
	if err != nil {
		return err
	}
	var data bytes.Buffer
	if err = t.Option("missingkey=error").Execute(&data, values); err != nil {
		return err
	}
	return write(name, data.Bytes(), 0644)
}
func (j job) linux() error {
	if j.layer == "" {
		return errors.New("set --layer-shell to the verified GTK runtime directory")
	}
	tree := filepath.Join(j.work, "package")
	for _, name := range []string{"libgtk4-layer-shell.so.0", "gtk4-layer-shell.LICENSE"} {
		b, err := file(filepath.Join(j.layer, name))
		if err != nil {
			return err
		}
		if name == "libgtk4-layer-shell.so.0" {
			if err = artifact.Machine(b, j.target); err != nil {
				return err
			}
		}
		if err = write(filepath.Join(j.stage, name), b, 0644); err != nil {
			return err
		}
	}
	names, err := Members(j.stage)
	if err != nil {
		return err
	}
	var size int64
	add := func(src, dst string, mode fs.FileMode) error {
		b, err := file(src)
		if err != nil {
			return err
		}
		size += (int64(len(b)) + 1023) / 1024
		return write(filepath.Join(tree, dst), b, mode)
	}
	for _, name := range names {
		mode := fs.FileMode(0644)
		switch name {
		case "dzc", "dzc-service", "dzc-desktop":
			mode = 0755
		}
		if err = add(filepath.Join(j.stage, name), filepath.Join("usr", "lib", Product, name), mode); err != nil {
			return err
		}
	}
	if err = add(filepath.Join(j.root, "packaging/linux/dezirclip-mygo"), "usr/bin/dezirclip-mygo", 0755); err != nil {
		return err
	}
	if err = add(filepath.Join(j.root, "packaging/linux/DezirClip-MyGo.desktop"), "usr/share/applications/DezirClip-MyGo.desktop", 0644); err != nil {
		return err
	}
	for side, icon := range map[int]string{32: "32x32", 128: "128x128", 256: "128x128@2x"} {
		if err = add(filepath.Join(j.root, "packaging/icons/"+icon+".png"), fmt.Sprintf("usr/share/icons/hicolor/%dx%d/apps/dezirclip-mygo.png", side, side), 0644); err != nil {
			return err
		}
	}
	if err = filepath.WalkDir(tree, func(path string, d fs.DirEntry, err error) error {
		if err == nil && d.IsDir() {
			return os.Chmod(path, 0755)
		}
		return err
	}); err != nil {
		return err
	}
	spec := filepath.Join(j.work, "native.spec")
	if err = templateFile(j.root, "native.spec.tmpl", spec, j.v); err != nil {
		return err
	}
	if _, err = run(j.work, nil, 5*time.Minute, "rpmbuild", "-bb", "--define", "_topdir "+j.work, spec); err != nil {
		return err
	}
	rpms, err := filepath.Glob(filepath.Join(j.work, "RPMS", j.target.CPU, "*.rpm"))
	if err != nil || len(rpms) != 1 {
		return errors.New("expected exactly one host-architecture rpm")
	}
	b, err := file(rpms[0])
	if err != nil {
		return err
	}
	rpm := filepath.Join(j.out, fmt.Sprintf("%s-%s-%s.%s.rpm", Product, j.v.RPMVersion, j.v.RPMRelease, j.target.CPU))
	if err = write(rpm, b, 0644); err != nil {
		return err
	}
	control := filepath.Join(tree, "DEBIAN", "control")
	meta := struct {
		version.Result
		Arch string
		Size int64
	}{j.v, j.target.Arch(), size}
	if err = templateFile(j.root, "control.tmpl", control, meta); err != nil {
		return err
	}
	deb := filepath.Join(j.out, Product+"_"+j.v.Version+"_"+j.target.Arch()+".deb")
	if _, err = run(j.work, nil, 4*time.Minute, "dpkg-deb", "--root-owner-group", "-Zzstd", "-z3", "--build", tree, deb); err != nil {
		return err
	}
	if _, err = run(j.root, nil, 6*time.Minute, "bash", "scripts/compat/build-appimage.sh", "mygo", deb, j.out); err != nil {
		return err
	}
	label := j.target.CPU
	if label == "x86_64" {
		label = "amd64"
	}
	image := filepath.Join(j.out, Product+"_"+j.v.Version+"_"+label+".AppImage")
	if err = appimage.Prepare(image, "v"+j.v.Version); err != nil {
		return err
	}
	for _, archive := range []string{rpm, deb} {
		dir := filepath.Join(j.work, "installed"+filepath.Ext(archive))
		if err = os.Mkdir(dir, 0755); err != nil {
			return err
		}
		if archive == rpm {
			_, err = run(dir, nil, time.Minute, "bash", "-o", "pipefail", "-c", `rpm2cpio "$1" | cpio -idm --no-absolute-filenames --quiet`, "unpack", archive)
		} else {
			_, err = run(dir, nil, time.Minute, "dpkg-deb", "-x", archive, dir)
		}
		if err != nil {
			return err
		}
		if err = Compare(j.stage, filepath.Join(dir, "usr", "lib", Product), true); err != nil {
			return err
		}
		if err = j.launch(filepath.Join(dir, "usr/bin/dezirclip-mygo")); err != nil {
			return err
		}
	}
	return j.launch(image)
}

func (j job) launch(exe string) error {
	env := []string{"APPIMAGE_EXTRACT_AND_RUN=1", "DEZIRCLIP_DB_PATH=" + filepath.Join(j.work, "isolated.db")}
	out, err := run(j.work, env, 2*time.Minute, exe, "--build-info")
	if err != nil {
		return err
	}
	var info struct {
		Component string
		Version   string `json:"component_version"`
		Revision  string `json:"source_revision"`
		Target    string
	}
	if json.Unmarshal(out, &info) != nil || info.Component != "mygo-desktop" || info.Target != j.target.Triple() || info.Version != j.v.Version || info.Revision != j.revision {
		return errors.New("unexpected packaged desktop identity")
	}
	_, err = run(j.work, env, 2*time.Minute, exe, "--native-tools-check")
	return err
}
