package acceptance

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/qiyuanhuakai/dezirclip/tools/internal/artifact"
	"github.com/qiyuanhuakai/dezirclip/tools/internal/bundle"
	"github.com/qiyuanhuakai/dezirclip/tools/internal/upgrade"
	"golang.org/x/mod/semver"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

const uninstallKey = `Software\Microsoft\Windows\CurrentVersion\Uninstall\DezirClip-MyGo`

func registration(root, version string) error {
	key, err := registry.OpenKey(registry.CURRENT_USER, uninstallKey, registry.READ|registry.WOW64_64KEY)
	if root == "" && errors.Is(err, registry.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer key.Close()
	if root == "" {
		return errors.New("unexpected existing Windows registration")
	}
	location, _, err := key.GetStringValue("InstallLocation")
	if err != nil || !strings.EqualFold(filepath.Clean(location), root) {
		return errors.New("incorrect registered Windows directory")
	}
	value, _, err := key.GetStringValue("DisplayVersion")
	if err != nil || value != version {
		return errors.New("incorrect registered Windows version")
	}
	return nil
}
func (s *suite) setup(exe string, reject bool, options ...string) error {
	child := *s
	ctx, cancel := context.WithTimeout(s, 2*time.Minute)
	defer cancel()
	child.Context = ctx
	cmd := child.command(s.root, nil, append([]string{exe, "/S"}, options...)...)
	err := cmd.Run()
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if reject {
		if err == nil || cmd.ProcessState == nil || cmd.ProcessState.ExitCode() != 2 {
			return fmt.Errorf("expected controlled refusal from %s, got %v", filepath.Base(exe), err)
		}
		return nil
	}
	if err != nil {
		return fmt.Errorf("%s: %w", filepath.Base(exe), err)
	}
	return nil
}
func (s *suite) heldFile(root, setup, filename string) error {
	handle, err := windows.CreateFile(windows.StringToUTF16Ptr(filepath.Join(root, filename)), windows.GENERIC_READ, 0, nil, windows.OPEN_EXISTING, 0, 0)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(handle)
	if err = s.setup(setup, true); err != nil {
		return err
	}
	return s.setup(filepath.Join(root, "uninstall.exe"), true, "_?="+root)
}

func windowsInstaller(s *suite) error {
	return s.installer(os.Getenv("DZC_TEST_INSTALLER"), nil)
}

func (s *suite) installer(setup string, job *packageTest) error {
	if err := disposableWindows(); err != nil {
		return err
	}
	if !filepath.IsAbs(setup) || !filepath.IsAbs(os.Getenv("LOCALAPPDATA")) || !filepath.IsAbs(os.Getenv("APPDATA")) {
		return fmt.Errorf("%w: installed test paths", missing)
	}
	digest, err := artifact.HashFile(setup)
	if err != nil {
		return err
	}
	name := bundle.Product
	if job == nil && os.Getenv("DZC_UNICODE_INSTALL") == "1" {
		name += "-测试-Ω"
	}
	root := filepath.Join(os.Getenv("LOCALAPPDATA"), "Programs", name)
	shortcut := filepath.Join(os.Getenv("APPDATA"), "Microsoft", "Windows", "Start Menu", "Programs", "DezirClip MyGo", "DezirClip MyGo.lnk")
	absent := func(path string) bool { _, e := os.Lstat(path); return errors.Is(e, os.ErrNotExist) }
	if !absent(root) || !absent(shortcut) || registration("", "") != nil {
		return errors.New("refusing to change an existing install or registration")
	}
	members, err := bundle.Members(s.bin)
	if err != nil {
		return err
	}
	if len(members) < 6 {
		return errors.New("missing staged file inventory")
	}
	if job != nil {
		for _, old := range job.previous {
			if e := job.upgrade(setup, root, old); e != nil {
				return fmt.Errorf("upgrade from %s: %w", old.Version, e)
			}
		}
	}
	// 0.4.4 predates the dynamic library. Only an authenticated historical
	// replay can arrive here without one.
	legacy := job != nil && job.current.Version == upgrade.PreModule && job.current.Module == ""
	verify := func() error {
		if err := registration(root, s.version); err != nil {
			return err
		}
		if err := bundle.Compare(s.bin, root, false); err != nil {
			return err
		}
		owner, e := os.ReadFile(filepath.Join(root, "mygo-installation.ini"))
		if e != nil || !bytes.HasPrefix(owner, []byte{0xff, 0xfe}) || absent(shortcut) {
			return errors.New("missing ownership record or shortcut")
		}
		if legacy {
			return nil
		}
		return s.invoke(root, nil, filepath.Join(root, "dzc-desktop.exe"), "--native-tools-check")
	}
	if err = s.setup(setup, false); err != nil {
		return err
	}
	if err = verify(); err != nil {
		return err
	}
	keep := filepath.Join(root, "user-preserved.txt")
	if err = os.WriteFile(keep, []byte("Keep user data"), 0600); err != nil {
		return err
	}
	// Verify the updater's parent-exit handshake and actual clipboard
	// delivery using native controls in the installed program.
	if err = windowsInteraction(s, root, "-NativeMain", "-UpdateInstaller", setup); err != nil {
		return err
	}
	if err = verify(); err != nil {
		return err
	}
	if err = windowsInteraction(s, root, "-QuickPasteFollowPointer"); err != nil {
		return err
	}
	// New installers exercise the DLL lock with live ownership receipts.
	restore := job == nil || semver.Compare("v"+job.current.Version, "v0.5.0-rc.4") >= 0
	locked := []string{"dzc-service.exe"}
	if legacy {
		locked = append(locked, "dzc.exe")
	} else if !restore {
		locked = append(locked, "dzc_native.dll")
	}
	for _, path := range locked {
		if err = s.heldFile(root, setup, path); err != nil {
			return err
		}
		if err = verify(); err != nil {
			return err
		}
	}
	preserved := func() error {
		data, err := os.ReadFile(keep)
		if err != nil || string(data) != "Keep user data" {
			return errors.New("user file changed")
		}
		return nil
	}
	uninstall := func() error {
		if e := s.setup(filepath.Join(root, "uninstall.exe"), false, "_?="+root); e != nil {
			return e
		}
		for _, n := range members {
			if !absent(filepath.Join(root, n)) {
				return fmt.Errorf("member %s remains after uninstall", n)
			}
		}
		if !absent(shortcut) || registration("", "") != nil {
			return errors.New("uninstall left registration")
		}
		return preserved()
	}
	// Historical package replay must use that release's uninstall contract.
	if restore {
		err = s.checkSystemRestore(root, setup, verify, uninstall)
	} else {
		err = uninstall()
	}
	if err != nil {
		return err
	}
	for _, interrupted := range []bool{false, true} {
		if interrupted {
			if absent(filepath.Join(root, "mygo-installation.ini")) {
				return errors.New("missing install receipt")
			}
			if err = os.WriteFile(filepath.Join(root, "dzc.exe"), []byte("interrupted payload"), 0600); err != nil {
				return err
			}
		}
		if err = s.setup(setup, false); err != nil {
			return err
		}
		if err = verify(); err != nil {
			return err
		}
		if err = preserved(); err != nil {
			return err
		}
		if err = uninstall(); err != nil {
			return err
		}
	}
	if actual, e := artifact.HashFile(setup); e != nil || digest != actual {
		return errors.New("installer changed during verification")
	}
	return nil
}
