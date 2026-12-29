package acceptance

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

func kwin(s *suite) error {
	image := os.Getenv("DZC_KWIN_TEST_IMAGE")
	if image == "" {
		return fmt.Errorf("%w: build the KWin fixture and set DZC_KWIN_TEST_IMAGE", missing)
	}
	if strings.HasPrefix(image, "-") {
		return errors.New("invalid KWin fixture image")
	}
	if err := require("docker"); err != nil {
		return err
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	args := []string{"docker", "run", "--rm", "--pull", "never", "--network", "none", "--shm-size", "512m"}
	inputs := map[string]string{"dev": exe, "kwin.sh": filepath.Join(s.root, "tests/fixtures/kwin.sh"), "Cargo.toml": filepath.Join(s.root, "Cargo.toml"), "packaging/desktop.json": filepath.Join(s.root, "packaging/desktop.json")}
	for _, file := range []string{"dzc", "dzc-service", "dzc-desktop", "libdzc_native.so"} {
		inputs[file] = s.binary(file)
	}
	for name, path := range inputs {
		if inf, err := os.Stat(path); err != nil || !inf.Mode().IsRegular() {
			return fmt.Errorf("%w: KWin fixture input %s", missing, name)
		}
		args = append(args, "-v", path+":/fixture/"+name+":ro")
	}
	return s.unit("", append(args, image, "timeout", "240", "dbus-run-session", "--", "bash", "kwin.sh")...)
}
