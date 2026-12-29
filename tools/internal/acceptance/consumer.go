package acceptance

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"

	"github.com/qiyuanhuakai/dezirclip/tools/internal/mygo"
)

func allowedDependency(pkg string) bool {
	p := "/" + strings.ToLower(pkg) + "/"
	for _, deny := range []string{"/mygo/", "/deziro-ui/", "/fyne.io/", "/gioui.org/", "/wailsapp/", "/go-gtk/", "/gotk3/", "/qt/", "/andlabs/ui/", "/webview/", "/ebiten/", "/gio/", "/walk/", "/systray/", "/xgb/", "/x/mobile/"} {
		if strings.Contains(p, deny) {
			return false
		}
	}
	return true
}

func (s *suite) buildConsumer(dir string, canvas bool) (string, error) {
	base := filepath.Join(s.root, "scripts", "tests", "fixtures", "history-consumer")
	for _, name := range []string{"headless.go", "canvas.go"} {
		if err := copyOne(filepath.Join(base, name), filepath.Join(dir, name), 0600); err != nil {
			return "", err
		}
	}
	quote := func(name string) string { return strconv.Quote(filepath.ToSlash(filepath.Join(s.root, name))) }
	mod := fmt.Sprintf(`module dezirclip-history-consumer-fixture

go 1.27.3

require github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface v0.0.0

replace github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface => %s
replace github.com/qiyuanhuakai/dezirclip/clients/go => %s
`, quote("frontends/dzc-surface"), quote("clients/go"))
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte(mod), 0600); err != nil {
		return "", err
	}
	// The fresh module has no access to a parent go.work, product sources
	// beyond the public packages or cgo. Resolve the reviewed graph only.
	env := append(os.Environ(), "GOWORK=off", "GOTOOLCHAIN=local", "CGO_ENABLED=0")
	exe := filepath.Join(dir, suffix("history-consumer"))
	args := []string{"go", "build", "-mod=mod", "-o", exe}
	var patch mygo.Prepared
	var before mygo.Snapshot
	if canvas {
		var err error
		patch, err = mygo.Prepare(s.root, dir)
		if err != nil {
			return "", err
		}
		before, err = patch.Snapshot()
		if err != nil {
			return "", err
		}
		if err = s.invoke(dir, env, "go", "mod", "edit", "-replace=github.com/egoist/mygo="+patch.Patched); err != nil {
			return "", err
		}
		args = append(args, "-tags=history_canvas,mygo_nodownload,mygo_noinspector")
	}
	if err := s.invoke(dir, env, append(args, ".")...); err != nil {
		return "", err
	}
	if canvas {
		after, err := patch.Snapshot()
		if err != nil {
			return "", err
		}
		if before != after {
			return "", errors.New("patched toolkit changed during build")
		}
	} else {
		cmd := s.command(dir, env, "go", "list", "-deps", "-mod=readonly", ".")
		cmd.Stderr = os.Stderr
		data, err := cmd.Output()
		if err != nil {
			return "", err
		}
		deps := strings.Fields(string(data))
		if len(deps) == 0 {
			return "", errors.New("empty dependency list")
		}
		for _, pkg := range deps {
			if !allowedDependency(pkg) {
				return "", fmt.Errorf("headless consumer imports %s", pkg)
			}
		}
		fmt.Fprintln(os.Stderr, "Independent headless module verified", len(deps), "dependencies")
	}
	return exe, nil
}

func (s *suite) consumer(canvas bool, drive func(*suite, profile, string) error) (err error) {
	if runtime.GOOS == "darwin" {
		return fmt.Errorf("%w: standalone service required", missing)
	}
	if err = require(s.binary("dzc"), s.binary("dzc-service"), "go"); err != nil {
		return err
	}
	p, err := scratch()
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, p.close()) }()
	exe, err := s.buildConsumer(p.dir, canvas)
	if err != nil {
		return err
	}
	for _, name := range []string{"dzc", "dzc-service"} {
		if err = copyOne(s.binary(name), filepath.Join(p.dir, suffix(name)), 0700); err != nil {
			return err
		}
	}
	p.env = append(p.env, "DZC_HISTORY_FIXTURE_VERSION="+s.version,
		"DZC_HISTORY_FIXTURE_OCR="+filepath.Join(s.root, "frontends", "dzc-surface", "cmd", "dzc-desktop", "testdata", "ocr-clipboard.png"))
	return drive(s, p, exe)
}
func headless(s *suite) error { return s.consumer(false, driveHeadless) }

func driveHeadless(s *suite, p profile, exe string) error {
	return s.withHistory(p, func() error { return s.invoke(p.dir, p.env, exe) })
}
func (s *suite) withHistory(p profile, drive func() error) (err error) {
	cli := filepath.Join(p.dir, suffix("dzc"))
	if err = s.invoke(p.dir, p.env, cli, "service", "start", "--no-capture"); err != nil {
		return err
	}
	defer func() { err = errors.Join(err, s.stopService(p.dir, cli, p.env)) }()
	for i := range 43 {
		cmd := s.command(p.dir, p.env, cli, "add", fmt.Sprintf("History consumer fixture %02d", i))
		cmd.Stderr = os.Stderr
		if err = cmd.Run(); err != nil {
			return err
		}
	}
	return drive()
}
