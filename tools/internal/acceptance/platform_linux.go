package acceptance

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

func writeMarker(runtime string) error {
	return os.WriteFile(filepath.Join(runtime, "dezirclip-isolated-wayland-fixture"), []byte(privateMarker), 0600)
}
func platformX11(s *suite) (err error) {
	if err = require("Xvfb", "xvfb-run", "xclip", "cc", "dbus-run-session"); err != nil {
		return err
	}
	test, err := s.rustTests("dzc-platform")
	if err != nil {
		return err
	}
	p, err := scratch()
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, p.close()) }()
	if err = writeMarker(p.runtime); err != nil {
		return err
	}
	if err = os.WriteFile(filepath.Join(p.runtime, "p94-private-native-fixture"), []byte("synthetic-p94-native-only\n"), 0600); err != nil {
		return err
	}
	env := append(p.env, "LANG=C.UTF-8", "XDG_SESSION_TYPE=x11", "XDG_DATA_HOME="+p.runtime, "DEZIRCLIP_RUN_LINUX_CLIPBOARD_SMOKE_TESTS=1", "DEZIRCLIP_RUN_LINUX_SHORTCUT_SMOKE_TESTS=1")
	for _, name := range []string{
		"capture::echo::tests::isolated_x11_written_payloads_match_reader_echo_and_only_explicit_copy_is_skipped",
		"capture::listener::tests::isolated_x11_monitor_probe_negotiates_without_a_worker",
		"capture::reader::tests::isolated_x11_file_images_recapture_after_delete_text_and_another_image",
		"capture::reader::tests::isolated_x11_reader_keeps_text_html_and_file_priority",
		"capture::subscription::tests::isolated_x11_subscription_stops_and_joins",
		"capture::x11_clipboard::tests::linux_clipboard_owner_keeps_image_available_after_setter_returns",
		"capture::x11_clipboard::tests::linux_clipboard_owner_keeps_text_available_after_setter_returns",
		"capture::x11_privacy::tests::isolated_x11_metadata_is_bounded_and_same_owner_replacement_revokes_the_snapshot",
		"runtime::tests::isolated_x11_private_owner_retains_files_and_releases_only_its_selection",
		"runtime::x11::tests::isolated_x11_ports_probe_source_and_explicit_paste",
		"shortcut::x11::tests::isolated_x11_shortcuts_conflict_repeat_release_and_re_register",
	} {
		if _, err = s.oneTest(p.dir, env, test.exe, name, "xvfb-run", "-a", "-s", "-screen 0 1024x768x24 -noreset -nolisten tcp"); err != nil {
			return err
		}
	}
	if _, e := os.Stat("/tmp/.X11-unix/X65530"); !os.IsNotExist(e) {
		return errors.New("negative display reserved")
	}
	for _, row := range []struct{ name, key string }{
		{"isolated_disabled_shortcuts_never_connect_or_register", "DEZIRCLIP_DISABLE_LINUX_SERVICES=global_shortcut"},
		{"isolated_wayland_shortcuts_are_unsupported_before_x11_access", "XDG_SESSION_TYPE=wayland"},
	} {
		if _, err = s.oneTest(p.dir, append(env, "DISPLAY=:65530", row.key), test.exe, "shortcut::x11::tests::"+row.name); err != nil {
			return err
		}
	}
	if _, err = s.oneTest(p.dir, append(env, "XDG_SESSION_TYPE=wayland", "WAYLAND_DISPLAY=wayland-p94-setup", "DEZIRCLIP_RUN_STARTUP_CANCEL_FIXTURE=1"), test.exe,
		"capture::subscription::tests::isolated_pending_wayland_setup_cancels_as_a_successful_stop"); err != nil {
		return err
	}
	return s.restartX11(p, env, test.exe)
}

func (s *suite) restartX11(p profile, env []string, test string) error {
	authority := filepath.Join(p.runtime, "Xauthority")
	secret := make([]byte, 16)
	if _, err := rand.Read(secret); err != nil {
		return err
	}
	cookie := func(num string) error {
		b := []byte{255, 255}
		for _, field := range [][]byte{nil, []byte(num), []byte("MIT-MAGIC-COOKIE-1"), secret} {
			b = binary.BigEndian.AppendUint16(b, uint16(len(field)))
			b = append(b, field...)
		}
		return os.WriteFile(authority, b, 0600)
	}
	start := func(num string) (string, *child, error) {
		if err := cookie(num); err != nil {
			return "", nil, err
		}
		r, w, err := os.Pipe()
		if err != nil {
			return "", nil, err
		}
		defer r.Close()
		args := []string{"Xvfb", "-displayfd", "3", "-auth", authority, "-screen", "0", "1024x768x24", "-noreset", "-nolisten", "tcp"}
		if num != "" {
			args = append(args, ":"+num)
		}
		cmd := s.command(p.dir, env, args...)
		cmd.ExtraFiles = []*os.File{w}
		cmd.Stderr = os.Stderr
		err = cmd.Start()
		w.Close()
		if err != nil {
			return "", nil, err
		}
		proc := watch(cmd)
		_ = r.SetReadDeadline(time.Now().Add(5 * time.Second))
		var raw [32]byte
		n, e := r.Read(raw[:])
		got := strings.TrimSpace(string(raw[:n]))
		if _, bad := strconv.ParseUint(got, 10, 16); e != nil || bad != nil || num != "" && num != got {
			proc.stop()
			return "", nil, errors.New("private Xvfb did not claim its display")
		}
		if err = cookie(got); err != nil {
			proc.stop()
			return "", nil, err
		}
		return got, proc, nil
	}
	display, first, err := start("")
	if err != nil {
		return err
	}
	defer first.stop()
	env = append(env, "DISPLAY=:"+display, "XAUTHORITY="+authority, "DEZIRCLIP_RUN_XFIXES_RESTART_FIXTURE=1")
	const name = "capture::subscription::tests::isolated_established_xfixes_loss_falls_back_and_recovers_after_server_restart"
	return s.interruptTest(p.dir, env, test, name, filepath.Join(p.runtime, "p94-xfixes-ready"), func() (*child, error) {
		_ = first.cmd.Process.Signal(syscall.SIGTERM)
		if err := first.wait(s, 4*time.Second); err != nil {
			return nil, err
		}
		_, second, err := start(display)
		if err != nil {
			return nil, err
		}
		return second, os.WriteFile(filepath.Join(p.runtime, "p94-x11-restarted"), nil, 0600)
	})
}
func (s *suite) interruptTest(dir string, env []string, test, name, ready string, interrupt func() (*child, error)) error {
	var stdout bytes.Buffer
	cmd := s.command(dir, env, test, "--ignored", "--exact", name, "--nocapture")
	cmd.Stdout = &stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Start(); err != nil {
		return err
	}
	proc := watch(cmd)
	defer func() { proc.stop(); os.Stderr.Write(stdout.Bytes()) }()
	ctx, cancel := context.WithTimeout(s, 15*time.Second)
	defer cancel()
	for {
		if info, err := os.Lstat(ready); err == nil && info.Mode().IsRegular() {
			break
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("ready marker: %w", ctx.Err())
		case <-proc.done:
			return fmt.Errorf("%s exited before readiness", name)
		case <-time.After(12 * time.Millisecond):
		}
	}
	replacement, err := interrupt()
	if replacement != nil {
		defer replacement.stop()
	}
	if err != nil {
		return err
	}
	if err = proc.wait(s, 16*time.Second); err != nil {
		return err
	}
	return exactOutput(stdout.Bytes(), name)
}
func serviceX11(s *suite) (err error) {
	if err = require("cc", "xvfb-run", "dbus-run-session", "xclip", s.binary("dzc-service")); err != nil {
		return err
	}
	st, err := s.rustTests("dzc-service", "native-screen")
	if err != nil {
		return err
	}
	p, err := scratch()
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, p.close()) }()
	target := filepath.Join(p.dir, "target")
	if err = s.unit("", "cc", "scripts/tests/fixtures/x11-paste-target.c", "-lX11", "-o", target); err != nil {
		return err
	}
	for _, capture := range []bool{false, true} {
		env := append(p.env, "XDG_SESSION_TYPE=x11", "DZC_TEST_SERVICE="+s.binary("dzc-service"), "DZC_TEST_XVFB_SCREEN=1", "DZC_TEST_X11_QUEUE_TARGET="+target)
		if capture {
			env = append(env, "DZC_TEST_XVFB_CAPTURE=1")
		}
		if _, err = s.oneTest(p.dir, env, st.exe, "desktop_protocol_tests::installed_service_serves_desktop_tools_without_a_webview", "xvfb-run", "-a", "-s", "-screen 0 640x480x24 -nolisten tcp", "dbus-run-session", "--"); err != nil {
			return err
		}
	}
	return nil
}
