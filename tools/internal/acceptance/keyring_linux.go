package acceptance

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/qiyuanhuakai/dezirclip/tools/internal/artifact"
)

func init() { privateSecrets = keyring }

func keyring(s *suite, verify func([]string) error) error {
	if err := require("dbus-daemon", "gnome-keyring-daemon", "gdbus", "tesseract"); err != nil {
		return err
	}
	p, err := scratch()
	if err != nil {
		return err
	}
	defer p.close()
	root := filepath.Join(p.dir, "dezirclip-private")
	if err = os.Mkdir(root, 0700); err != nil {
		return err
	}
	if err = os.WriteFile(filepath.Join(root, ".dzc-private-ss-qa-v1"), []byte("synthetic-fixture-only\n"), 0600); err != nil {
		return err
	}
	var env []string
	for _, v := range p.env {
		if strings.HasPrefix(v, "GNOME_KEYRING_") || strings.HasPrefix(v, "DEZIRCLIP_") || strings.HasPrefix(v, "TIEZ_") || strings.HasPrefix(v, "GIT_") {
			continue
		}
		env = append(env, v)
	}
	for name, sub := range map[string]string{"HOME": "home", "XDG_RUNTIME_DIR": "runtime", "XDG_DATA_HOME": "data", "XDG_CACHE_HOME": "cache", "XDG_CONFIG_HOME": "config"} {
		path := filepath.Join(root, sub)
		if err = os.Mkdir(path, 0700); err != nil {
			return err
		}
		env = append(env, name+"="+path)
	}
	control := filepath.Join(root, "runtime", "keyring")
	if err = os.Mkdir(control, 0700); err != nil {
		return err
	}
	socket := filepath.Join(root, "runtime", "bus")
	addr := "unix:path=" + socket
	env = append(env, "DBUS_SESSION_BUS_ADDRESS="+addr, "GNOME_KEYRING_CONTROL="+control, "DZC_QA_FIXTURE_ROOT="+root)
	bus, err := s.start(root, env, "dbus-daemon", "--session", "--nofork", "--nopidfile", "--address="+addr)
	if err != nil {
		return err
	}
	defer bus.stop()
	if err = until(s, 5*time.Second, "private bus", func() bool { st, e := os.Stat(socket); return e == nil && st.Mode()&os.ModeSocket != 0 }); err != nil {
		return err
	}
	if err = os.Chmod(socket, 0600); err != nil {
		return err
	}
	daemon := s.command(root, env, "gnome-keyring-daemon", "--foreground", "--unlock", "--components=secrets", "--control-directory="+control)
	daemon.Stdin = strings.NewReader("disposable-fixture-only\n")
	if err = daemon.Start(); err != nil {
		return err
	}
	ring := watch(daemon)
	defer ring.stop()
	if err = until(s, 10*time.Second, "private keyring", func() bool {
		out, e := s.command(root, env, "gdbus", "call", "--session", "--dest", "org.freedesktop.DBus", "--object-path", "/org/freedesktop/DBus", "--method", "org.freedesktop.DBus.NameHasOwner", "org.freedesktop.secrets").Output()
		return e == nil && strings.TrimSpace(string(out)) == "(true,)"
	}); err != nil {
		return err
	}
	helper := s.example("release_receipt_preseed")
	digest, err := artifact.HashFile(helper)
	if err != nil {
		return err
	}
	for i, op := range []string{"seed", "check", "seed"} {
		out, e := s.command(root, env, helper, op, root).Output()
		if i < 2 {
			if e != nil || !bytes.Contains(out, []byte(`"private_environment_verified":true`)) {
				return errors.New("could not verify isolated credential")
			}
		} else {
			var failed *exec.ExitError
			if !errors.As(e, &failed) || failed.ExitCode() != 1 || !bytes.Contains(failed.Stderr, []byte("ExistingCredentialRefused")) {
				return errors.New("existing credential was not refused")
			}
		}
	}
	if err = verify(env); err != nil {
		return err
	}
	if h, e := artifact.HashFile(helper); e != nil || h != digest {
		return errors.New("private helper changed")
	}
	return nil
}
