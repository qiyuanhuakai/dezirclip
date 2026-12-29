package acceptance

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/MoeForge/moego/json"
	"github.com/qiyuanhuakai/dezirclip/tools/internal/artifact"
)

func (tx transaction) archSource(c *cliCheck) error {
	file, e := tx.Current.member(".src.tar.gz")
	if e != nil {
		return e
	}
	deb, e := tx.Current.member(".deb")
	if e != nil {
		return e
	}
	url := "https://github.com/qiyuanhuakai/dezirclip/releases/download/v" + tx.Current.Version + "/" + filepath.Base(deb)
	sha := tx.Current.Files[filepath.Base(deb)]
	for _, name := range []string{"PKGBUILD", ".SRCINFO"} {
		text := c.run(nil, "", 0, "bsdtar", "-xOf", file, "dezirclip-mygo-bin/"+name)
		c.check(strings.Count(text, url) == 1 && strings.Count(text, sha) == 1, "unbound Arch recipe: "+name)
	}
	return c.first
}

func (tx transaction) launch(c *cliCheck, name string) error {
	ext := managers[name]
	if name == "appimage" {
		ext = ".AppImage"
	}
	if ext == "" {
		return errors.New("unknown desktop package")
	}
	if name == "pacman" {
		if e := tx.archSource(c); e != nil {
			return e
		}
	}
	src, e := tx.Current.member(ext)
	if e != nil {
		return e
	}
	dir := filepath.Join(c.p.dir, "unpacked")
	if e = os.Mkdir(dir, 0700); e != nil {
		return e
	}
	var launcher string
	switch name {
	case "appimage":
		launcher = filepath.Join(c.p.dir, filepath.Base(src))
		if e = copyOne(src, launcher, 0700); e != nil {
			return e
		}
		if h, err := artifact.HashFile(launcher); err != nil || h != tx.Current.Files[filepath.Base(src)] {
			return errors.New("modified AppImage")
		}
		e = c.s.invoke(dir, append(c.p.env, "APPIMAGE_EXTRACT_AND_RUN="), launcher, "--appimage-extract")
		dir = filepath.Join(dir, "squashfs-root")
	case "dpkg":
		e = c.s.invoke(dir, c.p.env, "dpkg-deb", "--extract", src, dir)
	default:
		e = c.s.invoke(dir, c.p.env, "bsdtar", "-xf", src)
	}
	if e != nil {
		return e
	}
	if launcher == "" {
		launcher = filepath.Join(dir, "usr/bin/dezirclip-mygo")
	}
	bin := filepath.Join(dir, "usr/lib/DezirClip-MyGo")
	if tx.Old.Version != "" {
		previous, err := tx.Old.member(".AppImage")
		if err != nil {
			return err
		}
		old := filepath.Join(c.p.dir, filepath.Base(previous))
		if err = copyOne(previous, old, 0700); err != nil {
			return err
		}
		if h, err := artifact.HashFile(old); err != nil || h != tx.Old.Files[filepath.Base(previous)] {
			return errors.New("modified old AppImage")
		}
		if err = c.s.invoke(c.p.dir, append(c.p.env, "APPIMAGE_EXTRACT_AND_RUN="), old, "--appimage-extract"); err != nil {
			return err
		}
		c.packageInfo(filepath.Join(c.p.dir, "squashfs-root/usr/lib/DezirClip-MyGo"), old, tx.Old, tx.Target)
		c.beginUpgrade()
	}
	hashes := c.packageInfo(bin, launcher, tx.Current, tx.Target)
	if tx.Old.Version != "" {
		c.afterUpgrade(tx.Old.Version)
	} else {
		c.seedUpgrade()
	}
	if c.first != nil {
		return c.first
	}
	type instance struct {
		Mode  string
		State struct {
			ID string `json:"service_instance_id"`
		}
	}
	var started instance
	c.step("start", json.Unmarshal([]byte(c.call("service", "start", "--no-capture", "--json")), &started))
	if c.first != nil {
		return c.first
	}
	defer c.s.stopService(c.p.dir, c.exe, c.p.env)
	var ep struct{ PID int }
	c.step("endpoint", json.Unmarshal([]byte(c.call("service", "desktop-endpoint")), &ep))
	digest, err := artifact.HashFile(fmt.Sprintf("/proc/%d/exe", ep.PID))
	c.check(started.Mode == "service" && started.State.ID != "" && err == nil && digest == hashes["service"], "CLI started a different service")
	status := func() {
		var visible instance
		c.step("status", json.Unmarshal([]byte(c.call("service", "status", "--json")), &visible))
		c.check(visible.State.ID == started.State.ID, "service identity changed")
	}
	status()
	if c.first != nil {
		return c.first
	}
	wm, e := c.s.start(c.p.dir, c.p.env, "openbox", "--sm-disable")
	if e != nil {
		return e
	}
	defer wm.stop()
	d, e := openDisplay(c.s)
	if e != nil {
		return e
	}
	defer d.close()
	app, e := c.s.start(c.p.dir, c.p.env, launcher, "--show")
	if e != nil {
		return e
	}
	defer app.stop()
	e = until(c.s, 30*time.Second, "packaged history row", func() bool {
		if _, ok := d.find(d.registry, func(n node) bool { return strings.Contains(n.name, retainedMarker) }); !ok {
			return false
		}
		paths, _ := filepath.Glob("/proc/[0-9]*/exe")
		for _, n := range paths {
			actual, err := os.Readlink(n)
			if err == nil && filepath.Base(actual) == "dzc-desktop" {
				if hash, err := artifact.HashFile(n); err == nil && hash == hashes["mygo-desktop"] {
					return true
				}
			}
		}
		return false
	})
	if e != nil {
		return e
	}
	status()
	app.stop()
	c.retained(true)
	return c.first
}
