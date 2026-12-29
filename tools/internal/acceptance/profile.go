package acceptance

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// Keep UNIX-domain endpoints short. Never borrow a real user's profile,
// accessibility bus, live display or release credentials.
type profile struct {
	dir, runtime, db string
	env              []string
}

func scratch() (profile, error) {
	base := ""
	if runtime.GOOS != "windows" {
		base = "/tmp"
	}
	dir, err := os.MkdirTemp(base, "dzc-")
	if err != nil {
		return profile{}, err
	}
	p := profile{dir: dir, runtime: filepath.Join(dir, "run"), db: filepath.Join(dir, "profile", "history.db")}
	for _, d := range []string{p.runtime, filepath.Dir(p.db), filepath.Join(dir, "tmp"), filepath.Join(dir, "config"), filepath.Join(dir, "data"), filepath.Join(dir, "cache")} {
		if err = os.Mkdir(d, 0700); err != nil {
			p.close()
			return profile{}, err
		}
	}
	for _, kv := range os.Environ() {
		key, _, _ := strings.Cut(kv, "=")
		k := strings.ToUpper(key)
		if strings.HasPrefix(k, "DZC_") || strings.HasPrefix(k, "DEZIRCLIP_") || strings.HasPrefix(k, "MYGO_") ||
			strings.Contains(k, "TOKEN") || strings.Contains(k, "PRIVATE_KEY") || strings.Contains(k, "PASSWORD") ||
			strings.HasPrefix(k, "DBUS_") || strings.HasPrefix(k, "WAYLAND_") || strings.HasPrefix(k, "XDG_") ||
			k == "DISPLAY" || k == "AT_SPI_BUS_ADDRESS" || k == "XAUTHORITY" || k == "SSH_AUTH_SOCK" || k == "SESSION_MANAGER" {
			continue
		}
		p.env = append(p.env, kv)
	}
	p.env = append(p.env, "HOME="+dir, "XDG_RUNTIME_DIR="+p.runtime, "XDG_DATA_HOME="+filepath.Join(dir, "data"),
		"XDG_CACHE_HOME="+filepath.Join(dir, "cache"), "XDG_CONFIG_HOME="+filepath.Join(dir, "config"),
		"DEZIRCLIP_DB_PATH="+p.db, "TMPDIR="+filepath.Join(dir, "tmp"))
	if runtime.GOOS == "windows" {
		p.env = append(p.env, "APPDATA="+filepath.Join(dir, "config"), "LOCALAPPDATA="+filepath.Join(dir, "data"),
			"USERPROFILE="+dir, "TEMP="+filepath.Join(dir, "tmp"), "TMP="+filepath.Join(dir, "tmp"))
	}
	return p, nil
}
func (p profile) close() error { return os.RemoveAll(p.dir) }
func copyOne(src, dst string, mode os.FileMode) error {
	f, err := os.Open(src)
	if err != nil {
		return err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() {
		return fmt.Errorf("expected regular file %s", src)
	}
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_EXCL, mode)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, f)
	return errors.Join(err, out.Close())
}
func (s *suite) stopService(dir, cli string, env []string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	c := *s
	c.Context = ctx
	return c.invoke(dir, env, cli, "service", "stop")
}
