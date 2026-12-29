package acceptance

import (
	"bytes"
	"crypto/rand"
	"errors"
	"fmt"
	"image"
	"image/color"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/MoeForge/moego/json"
	"github.com/MoeForge/moego/png"
	"github.com/qiyuanhuakai/dezirclip/tools/internal/artifact"
)

// Mount only checked binaries and synthetic data. Never inherit the caller's
// display, bus, network, home, PID space or clipboard.
func (s *suite) wayland(worker string) (err error) {
	if err = require("bwrap", "sway", "swaymsg", "dbus-run-session", s.binary("dzc")); err != nil {
		return err
	}
	p, err := scratch()
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, p.close()) }()
	test, err := s.rustTests("dzc-platform")
	if err != nil {
		return err
	}
	if err = writeMarker(p.runtime); err != nil {
		return err
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	machine := make([]byte, 16)
	if _, err = rand.Read(machine); err != nil {
		return err
	}
	for name, text := range map[string]string{
		"sway.conf":          "xwayland disable\noutput * resolution 1280x720\nseat seat0 fallback true\nfor_window [title=\"^Fixture File Drag Source$\"] floating enable, border none\n",
		"machine-id":         fmt.Sprintf("%x\n", machine),
		"passwd":             fmt.Sprintf("fixture:x:%d:%d:Wayland test:/home/fixture:/bin/sh\n", os.Getuid(), os.Getgid()),
		"synthetic-file.txt": "synthetic file URI fixture\n",
	} {
		if err = os.WriteFile(filepath.Join(p.dir, name), []byte(text), 0600); err != nil {
			return err
		}
	}
	inputs := map[string]string{
		"dev": exe, "platform-tests": test.exe, "dzc": s.binary("dzc"),
		"Cargo.toml": filepath.Join(s.root, "Cargo.toml"), "packaging/desktop.json": filepath.Join(s.root, "packaging/desktop.json"),
	}
	if worker == "platform" {
		if err = s.compileNegativeServer(p, test.xml); err != nil {
			return err
		}
		inputs["protocol-fixture"] = filepath.Join(p.dir, "control")
	} else {
		inputs["dzc-service"] = s.binary("dzc-service")
		inputs["dzc-desktop"] = s.binary("dzc-desktop")
		inputs["libdzc_native.so"] = s.binary("libdzc_native.so")
		if worker != "history" {
			const lib = "libgtk4-layer-shell.so.0"
			if sdk := os.Getenv("DZC_GTK_SDK"); sdk != "" {
				inputs["lib/"+lib] = filepath.Join(sdk, "layer-shell", lib)
			}
			inputs["profile_fixture"] = s.example("profile_fixture")
			if inputs["wtype"], err = exec.LookPath("wtype"); err != nil {
				return fmt.Errorf("%w: wtype", missing)
			}
			if worker == "ring" || worker == "sequence" || worker == "drop" {
				opts, e := s.expect(s.root, p.env, nil, "pkg-config", "--cflags", "--libs", "gtk+-3.0")
				if e != nil {
					return e
				}
				editor := filepath.Join(p.dir, "entry")
				src := "tests/fixtures/gtk-entry.c"
				if worker == "drop" {
					src = "tests/fixtures/gtk-file-source.c"
				}
				if err = s.invoke(s.root, p.env, append([]string{"cc", src, "-o", editor}, strings.Fields(string(opts))...)...); err != nil {
					return err
				}
				inputs["editor"] = editor
			}
		}
	}
	env := []string{"PATH=/usr/bin:/bin", "HOME=/home/fixture", "XDG_RUNTIME_DIR=/fixture/run", "XDG_SESSION_TYPE=wayland",
		"WLR_BACKENDS=headless", "WLR_RENDERER=pixman", "WLR_LIBINPUT_NO_DEVICES=1", "LANG=C.UTF-8",
		"DEZIRCLIP_RUN_WAYLAND_SMOKE_TESTS=1", "GTK_A11Y=atspi", "GDK_BACKEND=wayland", "MYGO_GPU=0"}
	cmd := []string{"bwrap", "--unshare-all", "--die-with-parent", "--new-session", "--clearenv"}
	for _, path := range []string{"/usr", "/lib", "/lib64", "/bin", "/etc/fonts"} {
		if _, e := os.Stat(path); e == nil {
			cmd = append(cmd, "--ro-bind", path, path)
		}
	}
	cmd = append(cmd, "--proc", "/proc", "--dev", "/dev", "--tmpfs", "/tmp", "--dir", "/home/fixture",
		"--bind", p.dir, "/fixture", "--ro-bind", filepath.Join(p.dir, "machine-id"), "/etc/machine-id", "--ro-bind", filepath.Join(p.dir, "passwd"), "/etc/passwd")
	before := map[string]string{}
	for dest, src := range inputs {
		if st, e := os.Lstat(src); e != nil || !st.Mode().IsRegular() {
			return fmt.Errorf("missing or indirect fixture input: %s", dest)
		}
		before[dest], err = artifact.HashFile(src)
		if err != nil {
			return err
		}
		cmd = append(cmd, "--ro-bind", src, "/fixture/"+dest)
	}
	for _, pair := range env {
		k, v, _ := strings.Cut(pair, "=")
		cmd = append(cmd, "--setenv", k, v)
	}
	protocol := os.Getenv("DZC_WAYLAND_PROTOCOL")
	if protocol == "" {
		protocol = "wlr"
	}
	if protocol != "wlr" && protocol != "ext" {
		return errors.New("expected wlr or ext")
	}
	cmd = append(cmd, "--chdir", "/fixture", "--", "/fixture/dev", "--root", "/fixture", "test", "private-session", "wayland", worker, protocol)
	err = s.invoke(p.dir, p.env, cmd...)
	for dest, src := range inputs {
		if hash, e := artifact.HashFile(src); e != nil || hash != before[dest] {
			err = errors.Join(err, fmt.Errorf("test input changed %s", dest))
		}
	}
	return err
}

func (s *suite) compileNegativeServer(p profile, xml string) error {
	if xml == "" {
		return errors.New("locked protocol XML missing from Cargo build")
	}
	if err := require("cc", "wayland-scanner", "pkg-config"); err != nil {
		return err
	}
	source := filepath.Join(s.root, "tests/fixtures/wayland-negative.c")
	for _, name := range []string{xml, source} {
		hash, err := artifact.HashFile(name)
		if err != nil {
			return err
		}
		fmt.Fprintln(os.Stderr, filepath.Base(name), hash)
	}
	if err := s.invoke(p.dir, p.env, "wayland-scanner", "server-header", xml, "ext-data-control-server.h"); err != nil {
		return err
	}
	if err := s.invoke(p.dir, p.env, "wayland-scanner", "private-code", xml, "protocol.c"); err != nil {
		return err
	}
	opts, err := s.expect(p.dir, p.env, nil, "pkg-config", "--cflags", "--libs", "wayland-server")
	if err != nil {
		return err
	}
	args := []string{"cc", "-Wall", "-Wextra", "-Werror", "-I.", source, "protocol.c", "-o", "control"}
	return s.invoke(p.dir, p.env, append(args, strings.Fields(string(opts))...)...)
}

func (s *suite) compositor(worker, expected string) error {
	p := profile{dir: "/fixture", runtime: "/fixture/run", env: os.Environ()}
	marker, err := os.ReadFile(p.runtime + "/dezirclip-isolated-wayland-fixture")
	if err != nil || string(marker) != privateMarker || os.Getenv("XDG_RUNTIME_DIR") != p.runtime ||
		os.Getenv("DISPLAY") != "" || os.Getenv("WAYLAND_DISPLAY") != "" || os.Getenv("DBUS_SESSION_BUS_ADDRESS") != "" ||
		os.Getenv("HOME") != "/home/fixture" || os.Getenv("WLR_BACKENDS") != "headless" {
		return errors.New("Wayland acceptance requires a private namespace")
	}
	sw, err := s.start(p.dir, p.env, "sway", "--unsupported-gpu", "-c", "/fixture/sway.conf")
	if err != nil {
		return err
	}
	defer sw.stop()
	if err = until(s, 20*time.Second, "Sway socket and IPC", func() bool {
		sockets, _ := filepath.Glob(p.runtime + "/wayland-*")
		ipc, _ := filepath.Glob(p.runtime + "/sway-ipc.*.sock")
		if len(ipc) != 1 {
			return false
		}
		for _, sock := range sockets {
			info, e := os.Lstat(sock)
			if e != nil || info.Mode()&os.ModeSocket == 0 {
				continue
			}
			if s.command(p.dir, p.env, "swaymsg", "-s", ipc[0], "-t", "get_version").Run() != nil {
				continue
			}
			p.env = append(p.env, "WAYLAND_DISPLAY="+filepath.Base(sock), "SWAYSOCK="+ipc[0])
			return true
		}
		return false
	}); err != nil {
		return err
	}
	if err = s.waylandCapabilities(p, expected); err != nil {
		return err
	}
	if worker != "platform" {
		return s.waylandDesktop(p, worker)
	}
	for i, name := range []string{
		"wayland::tests::isolated_compositor_clipboard_lifecycle",
		"wayland::tests::isolated_uri_offer_falls_back_to_text_unless_local_files_exist",
		"runtime::tests::isolated_wayland_ports_owned_lifecycle_and_core_preflight",
	} {
		out, e := s.oneTest(p.dir, p.env, "/fixture/platform-tests", name)
		if e != nil {
			return e
		}
		if i == 0 && !bytes.Contains(out, []byte(`"protocol":"`+expected+`"`)) {
			return errors.New("wrong negotiated protocol")
		}
	}
	if err = s.roundTrips(p); err != nil {
		return err
	}
	for _, row := range []struct {
		label string
		keys  []string
	}{
		{"seat_name", []string{"DEZIRCLIP_WAYLAND_SEAT=dezirclip-nonexistent-seat"}},
		{"disabled", []string{"DEZIRCLIP_DISABLE_LINUX_SERVICES=wayland_clipboard"}},
		{"connection", []string{"WAYLAND_DISPLAY=wayland-does-not-exist", "DISPLAY=:65530"}},
		{"inherited_fd", []string{"WAYLAND_SOCKET=99", "DISPLAY=:65530"}},
	} {
		env := slices.Clone(p.env)
		if row.label == "inherited_fd" {
			env = slices.DeleteFunc(env, func(kv string) bool { return strings.HasPrefix(kv, "WAYLAND_DISPLAY=") })
		}
		if err = s.negative(p, append(env, row.keys...), row.label); err != nil {
			return err
		}
	}
	if err = s.interruptTest(p.dir, append(p.env, "DEZIRCLIP_WAYLAND_DISCONNECT_TEST=1"), "/fixture/platform-tests",
		"wayland::tests::isolated_disconnect_joins_owner_and_subscription", p.runtime+"/disconnect-ready", func() (*child, error) {
			sw.stop()
			return nil, nil
		}); err != nil {
		return err
	}
	for _, mode := range []string{"protocol", "seat", "permission"} {
		dir := p.dir + "/controlled-" + mode
		if err = os.Mkdir(dir, 0700); err != nil {
			return err
		}
		if err = writeMarker(dir); err != nil {
			return err
		}
		env := append(p.env, "XDG_RUNTIME_DIR="+dir, "WAYLAND_DISPLAY=wayland-negative")
		server, e := s.start(p.dir, env, "/fixture/protocol-fixture", mode)
		if e != nil {
			return e
		}
		err = until(s, 5*time.Second, "controlled server "+mode, func() bool {
			info, e := os.Stat(dir + "/wayland-negative")
			return e == nil && info.Mode()&os.ModeSocket != 0
		})
		if err == nil {
			err = s.negative(p, env, mode)
		}
		server.stop()
		if err != nil {
			return err
		}
	}
	return nil
}

func (s *suite) negative(p profile, env []string, label string) error {
	fmt.Fprintln(os.Stderr, "Negative Wayland fixture", label)
	_, err := s.oneTest(p.dir, append(env, "DEZIRCLIP_EXPECT_WAYLAND_FAILURE="+label), "/fixture/platform-tests",
		"wayland::tests::isolated_negative_capabilities_fail_closed_without_x11_fallback")
	return err
}
func (s *suite) waylandCapabilities(p profile, protocol string) error {
	raw, err := s.expect(p.dir, p.env, nil, "/fixture/dzc", "capabilities", "--json")
	if err != nil {
		return err
	}
	var c struct {
		Native  bool `json:"native_wayland"`
		Read    struct{ Availability struct{ Status string } }
		Wayland struct{ Connection struct{ Protocol string } }
		Paste   struct {
			Availability struct{ Status, Reason string }
		} `json:"auto_paste"`
		Source struct {
			Availability struct{ Status, Reason string }
		} `json:"resolve_source"`
	}
	if err = json.Unmarshal(raw, &c); err != nil {
		return err
	}
	if !c.Native || c.Read.Availability.Status != "available" || c.Wayland.Connection.Protocol != protocol ||
		c.Paste.Availability.Status != "unsupported" || c.Paste.Availability.Reason != "adapter_unavailable" ||
		c.Source.Availability.Status != "unsupported" || c.Source.Availability.Reason != "protocol_limit" {
		return fmt.Errorf("unexpected private compositor capabilities %+v", c)
	}
	return nil
}
func (s *suite) roundTrips(p profile) error {
	var data bytes.Buffer
	img := image.NewRGBA(image.Rect(0, 0, 2, 2))
	for i := range 4 {
		img.Set(i%2, i/2, color.RGBA{255, 0, 0, 255})
	}
	if err := png.Encode(&data, img); err != nil {
		return err
	}
	for _, row := range []struct {
		mime    string
		payload []byte
	}{
		{"text/plain", []byte("synthetic standalone owner text")},
		{"text/html", []byte("<b>synthetic standalone owner HTML</b>")},
		{"image/png", data.Bytes()},
		{"text/uri-list", []byte("file:///fixture/synthetic-file.txt\r\n")},
	} {
		if _, err := s.expect(p.dir, p.env, row.payload, "/fixture/dzc", "clipboard", "write", "-", "--mime", row.mime); err != nil {
			return err
		}
		read, err := s.expect(p.dir, p.env, nil, "/fixture/dzc", "clipboard", "read", "--mime", row.mime)
		if err != nil || !bytes.Equal(read, row.payload) {
			return fmt.Errorf("clipboard round trip %s: %v", row.mime, err)
		}
		formats, err := s.expect(p.dir, p.env, nil, "/fixture/dzc", "clipboard", "formats", "--json")
		var list []string
		if err != nil || json.Unmarshal(formats, &list) != nil || !slices.Contains(list, row.mime) {
			return fmt.Errorf("missing %s after writer exit", row.mime)
		}
	}
	return nil
}
