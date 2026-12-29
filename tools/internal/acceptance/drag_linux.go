package acceptance

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	x "github.com/jezek/xgb/xproto"
)

func (n *nativeSession) fileGesture(a, b image.Point, cancel bool) error {
	if e := n.move(a); e != nil {
		return e
	}
	time.Sleep(100 * time.Millisecond)
	if e := n.input(x.ButtonPress, 1, image.Point{}); e != nil {
		return e
	}
	time.Sleep(100 * time.Millisecond)
	for i := 1; i <= 30; i++ {
		if e := n.move(a.Add(b.Sub(a).Mul(i).Div(30))); e != nil {
			return e
		}
		time.Sleep(40 * time.Millisecond)
	}
	time.Sleep(500 * time.Millisecond)
	if cancel {
		if e := n.chord(escapeKey); e != nil {
			return e
		}
		time.Sleep(220 * time.Millisecond)
	}
	if e := n.input(x.ButtonRelease, 1, image.Point{}); e != nil {
		return e
	}
	time.Sleep(350 * time.Millisecond)
	return nil
}
func (n *nativeSession) offer(mime string, content []byte) (*child, error) {
	c := n.c
	cmd := c.s.command(c.p.dir, c.p.env, "xclip", "-selection", "clipboard", "-t", mime, "-i", "-quiet")
	cmd.Stdin = bytes.NewReader(content)
	if e := cmd.Start(); e != nil {
		return nil, e
	}
	return watch(cmd), nil
}
func (n *nativeSession) selection(mime string) []byte {
	c := n.c
	data, _ := c.s.command(c.p.dir, c.p.env, "timeout", "2", "xclip", "-selection", "clipboard", "-t", mime, "-o").Output()
	return data
}
func fixtureImage() []byte {
	im := image.NewRGBA(image.Rect(0, 0, 240, 160))
	for i := 0; i < len(im.Pix); i += 4 {
		copy(im.Pix[i:i+4], []byte{49, 195, 229, 255})
	}
	im.Set(0, 0, color.White)
	var b bytes.Buffer
	if e := png.Encode(&b, im); e != nil {
		return nil
	}
	return b.Bytes()
}
func filePaths(data []byte) []string {
	var all []string
	for _, raw := range strings.Fields(string(data)) {
		u, e := url.Parse(raw)
		if e != nil || u.Scheme != "file" || u.Host != "" || !filepath.IsAbs(u.Path) {
			return nil
		}
		all = append(all, u.Path)
	}
	return all
}

func (n *nativeSession) fileDrag() error {
	const target = "GTK file target"
	c := n.c
	p := c.p
	files := []string{filepath.Join(p.dir, "drag 文件 with spaces.txt"), filepath.Join(p.dir, "drag-image.png")}
	c.write(files[0], "Native copy fixture")
	bitmap := fixtureImage()
	if e := os.WriteFile(files[1], bitmap, 0600); e != nil {
		return e
	}
	proc, e := c.s.start(p.dir, p.env, n.editor, files[0], files[1])
	if e != nil {
		return e
	}
	defer proc.stop()
	if e = n.wait("GTK drop target", func() bool { return n.viewable(target) != 0 }); e != nil {
		return e
	}
	if e = n.trayItem("Show/Hide", true); e != nil {
		return e
	}
	if _, e = n.row(mainTitle, decoy); e != nil {
		return e
	}
	w := n.viewable(mainTitle)
	if e = x.ConfigureWindowChecked(n.xc, w, x.ConfigWindowX|x.ConfigWindowY, []uint32{350, 20}).Check(); e != nil {
		return e
	}
	if e = n.wait("distinct drag endpoints", func() bool { return n.bounds(w).Min.X >= 320 }); e != nil {
		return e
	}
	outside := n.bounds(n.viewable(target)).Min.Add(image.Pt(100, 100))
	drop, e := n.row(mainTitle, decoy)
	if e != nil {
		return e
	}
	if e = n.fileGesture(outside, drop, false); e != nil {
		return e
	}
	if b, _ := os.ReadFile(filepath.Join(p.dir, "requested")); string(b) != "1" {
		return errors.New("desktop did not request native file list")
	}
	row, e := n.row(mainTitle, "drag-image.png")
	if e != nil {
		return e
	}
	if !slices.Equal(filePaths(n.selection("text/uri-list")), files) {
		return errors.New("file drop changed original URI list")
	}
	if e = n.fileGesture(row, outside, false); e != nil {
		return e
	}
	received := func(i int) []string {
		b, _ := os.ReadFile(filepath.Join(p.dir, fmt.Sprintf("drop-%d", i)))
		return filePaths(b)
	}
	if e = n.wait("original file URIs at GTK target", func() bool { return slices.Equal(received(1), files) }); e != nil {
		return e
	}
	if c.read(files[0]) != "Native copy fixture" {
		return errors.New("drag affected source")
	}
	if got, e := os.ReadFile(files[1]); e != nil || !bytes.Equal(bitmap, got) {
		return errors.New("changed image file")
	}
	if e = n.fileGesture(row, outside, true); e != nil {
		return e
	}
	if len(received(2)) != 0 || n.viewable(mainTitle) != w || !slices.Equal(filePaths(n.selection("text/uri-list")), files) {
		return errors.New("cancel delivered files, hid history or changed clipboard")
	}
	const sentinel = "self-drop sentinel"
	owner, e := n.offer("UTF8_STRING", []byte(sentinel))
	if e != nil {
		return e
	}
	defer owner.stop()
	if _, e = n.row(mainTitle, sentinel); e != nil {
		return e
	}
	if row, e = n.row(mainTitle, "drag-image.png"); e != nil {
		return e
	}
	if drop, e = n.row(mainTitle, decoy); e != nil {
		return e
	}
	if e = n.fileGesture(row, drop, false); e != nil {
		return e
	}
	if string(n.selection("UTF8_STRING")) != sentinel {
		return errors.New("self-drop replaced clipboard")
	}
	pic, e := n.offer("image/png", bitmap)
	if e != nil {
		return e
	}
	defer pic.stop()
	if row, e = n.row(mainTitle, "Clipboard image"); e != nil {
		return e
	}
	if e = n.wait("thumbnail painted", func() bool { return n.painted(mainTitle, 49, 195, 229, 20) }); e != nil {
		return e
	}
	if e = n.fileGesture(row, outside, false); e != nil {
		return e
	}
	if e = n.wait("image export", func() bool { return len(received(2)) == 1 }); e != nil {
		return e
	}
	path := received(2)[0]
	// Linux transfers a leased, anonymous memory file through a short-lived
	// owner. Confirm it belongs to the test Service before reading it.
	var pid, fd int
	parsed, _ := fmt.Sscanf(path, "/proc/%d/fd/%d", &pid, &fd)
	link, _ := os.Readlink(path)
	exe, _ := os.Readlink(fmt.Sprintf("/proc/%d/exe", pid))
	if parsed != 2 || pid <= 1 || fd < 0 || path != fmt.Sprintf("/proc/%d/fd/%d", pid, fd) || exe != c.s.binary("dzc-service") || !strings.HasPrefix(link, "/memfd:") {
		return fmt.Errorf("unexpected image export (parsed=%d anonymous=%t owner=%s)", parsed, strings.HasPrefix(link, "/memfd:"), filepath.Base(exe))
	}
	data, e := os.ReadFile(path)
	if e != nil {
		return e
	}
	header, e := png.DecodeConfig(bytes.NewReader(data))
	if e != nil || header.Width != 240 || header.Height != 160 || !bytes.Equal(n.selection("image/png"), bitmap) || len(received(3)) != 0 {
		return errors.New("exported image, clipboard or drag cardinality changed")
	}
	c.call("privacy", "on")
	if c.first != nil {
		return c.first
	}
	return n.wait("image export revoked with privacy lock", func() bool { _, e := os.Stat(path); return os.IsNotExist(e) })
}
