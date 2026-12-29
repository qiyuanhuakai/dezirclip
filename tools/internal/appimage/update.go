// Package appimage fills the reserved update slot before signing, without
// re-linking the Type 2 runtime or moving its appended SquashFS.
package appimage

import (
	"bytes"
	"context"
	"crypto/sha1" // zsync transport checksum only. Release integrity uses SHA-256 and signatures.
	"encoding/binary"
	"errors"
	"fmt"
	"github.com/MoeForge/moego/regexp"
	"github.com/qiyuanhuakai/dezirclip/tools/internal/version"
	"golang.org/x/mod/semver"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

const Download = "https://github.com/qiyuanhuakai/dezirclip/releases/download/"

type Update struct {
	Info, URL, Alias string
	Machine          uint16
}

func Metadata(name, tag string) (Update, error) {
	v, err := version.Parse(tag)
	if err != nil || tag != "v"+v.Version || strings.Contains(tag, "+") {
		return Update{}, errors.New("invalid update tag")
	}
	for _, arch := range []string{"amd64", "aarch64"} {
		if name != "DezirClip-MyGo_"+v.Version+"_"+arch+".AppImage" {
			continue
		}
		u := Update{Machine: 62, URL: Download + tag + "/" + name, Alias: "DezirClip-MyGo-preview-" + arch + ".AppImage.zsync"}
		if arch == "aarch64" {
			u.Machine = 183
		}
		u.Info = "gh-releases-zsync|qiyuanhuakai|dezirclip|latest|DezirClip-MyGo_*_" + arch + ".AppImage.zsync"
		if semver.Prerelease(tag) != "" {
			u.Info = "zsync|" + Download + "updater-channels/" + u.Alias
		}
		return u, nil
	}
	return Update{}, errors.New("wrong Native AppImage target or version")
}
func section(src []byte, machine uint16) (int, error) {
	le := binary.LittleEndian
	fail := errors.New("invalid ELF64 Type 2 update section")
	if len(src) < 64 || string(src[:6]) != "\x7fELF\x02\x01" || string(src[8:11]) != "AI\x02" || le.Uint16(src[18:]) != machine || le.Uint16(src[58:]) != 64 {
		return 0, fail
	}
	table := le.Uint64(src[40:])
	count, sidx := uint64(le.Uint16(src[60:])), uint64(le.Uint16(src[62:]))
	if table < 64 || table > uint64(len(src)) || count*64 > uint64(len(src))-table || sidx >= count {
		return 0, fail
	}
	header := func(i uint64) []byte { return src[table+64*i : table+64*i+64] }
	names := header(sidx)
	offset, n := le.Uint64(names[24:]), le.Uint64(names[32:])
	if le.Uint32(names[4:]) != 3 || offset > uint64(len(src)) || n > uint64(len(src))-offset {
		return 0, fail
	}
	pool := src[offset : offset+n]
	found := 0
	for i := uint64(0); i < count; i++ {
		h := header(i)
		name := uint64(le.Uint32(h))
		if name >= n {
			return 0, fail
		}
		if !bytes.HasPrefix(pool[name:], []byte(".upd_info\x00")) {
			continue
		}
		pos := le.Uint64(h[24:])
		if found != 0 || le.Uint32(h[4:]) != 1 || pos < 64 || pos > table || table-pos < 1024 || le.Uint64(h[32:]) != 1024 {
			return 0, fail
		}
		found = int(pos)
	}
	if found == 0 {
		return 0, fail
	}
	return found, nil
}

var lengths = regexp.MustCompile(`^[12],([1-4]),([1-9]|1[0-6])$`)
var generator = regexp.MustCompile(`^0\.6\.[0-9]+$`)

func Verify(name, tag string, image, control []byte) error {
	meta, err := Metadata(name, tag)
	if err != nil {
		return err
	}
	start, err := section(image, meta.Machine)
	if err != nil {
		return err
	}
	field := make([]byte, 1024)
	copy(field, meta.Info)
	if !bytes.Equal(field, image[start:start+1024]) {
		return errors.New("wrong embedded AppImage update information")
	}
	end := bytes.Index(control, []byte("\n\n"))
	fail := errors.New("zsync metadata mismatch")
	if end < 1 || end > 2048 {
		return fail
	}
	header := map[string]string{}
	for _, row := range strings.Split(string(control[:end]), "\n") {
		key, val, ok := strings.Cut(row, ": ")
		if !ok || val == "" || header[key] != "" {
			return fail
		}
		header[key] = val
	}
	matches := lengths.FindStringSubmatch(header["Hash-Lengths"])
	if len(header) != 8 || len(matches) != 3 || !generator.MatchString(header["zsync"]) || header["MTime"] == "" || header["Filename"] != name ||
		header["URL"] != meta.URL || header["Length"] != strconv.Itoa(len(image)) || header["SHA-1"] != fmt.Sprintf("%x", sha1.Sum(image)) {
		return fail
	}
	block, e := strconv.Atoi(header["Blocksize"])
	weak, _ := strconv.Atoi(matches[1])
	strong, _ := strconv.Atoi(matches[2])
	if e != nil || block != 2048 && block != 4096 || len(control)-end-2 != (len(image)+block-1)/block*(weak+strong) {
		return fail
	}
	return nil
}
func Prepare(path, tag string) error {
	path, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	name := filepath.Base(path)
	u, err := Metadata(name, tag)
	if err != nil {
		return err
	}
	image, e := os.ReadFile(path)
	if e != nil {
		return e
	}
	start, e := section(image, u.Machine)
	if e != nil {
		return e
	}
	field := image[start : start+1024]
	clear(field)
	copy(field, u.Info)
	f, e := os.OpenFile(path, os.O_WRONLY, 0)
	if e != nil {
		return e
	}
	_, e = f.WriteAt(field, int64(start))
	if err = errors.Join(e, f.Close()); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 75*time.Second)
	defer cancel()
	actual, e := exec.CommandContext(ctx, path, "--appimage-updateinfo").Output()
	if e != nil || strings.TrimSpace(string(actual)) != u.Info {
		return fmt.Errorf("AppImage runtime rejected embedded metadata: %v", e)
	}
	makeControl := exec.CommandContext(ctx, "zsyncmake", "-u", u.URL, "-o", name+".zsync", name)
	makeControl.Dir = filepath.Dir(path)
	makeControl.Stderr = os.Stderr
	if e = makeControl.Run(); e != nil {
		return e
	}
	control, e := os.ReadFile(path + ".zsync")
	if e != nil {
		return e
	}
	return Verify(name, tag, image, control)
}
