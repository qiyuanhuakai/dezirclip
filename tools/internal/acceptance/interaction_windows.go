package acceptance

import (
	"fmt"
	"os"
	"path/filepath"
)

// The STA target and UI Automation probes require the interactive desktop.
// Never take over an operator's keyboard, real clipboard or installation.
func disposableWindows() error {
	if os.Getenv("GITHUB_ACTIONS") != "true" || os.Getenv("RUNNER_ENVIRONMENT") != "github-hosted" || !filepath.IsAbs(os.Getenv("RUNNER_TEMP")) {
		return fmt.Errorf("%w: disposable hosted Windows session required", missing)
	}
	return require("powershell.exe")
}
func windowsInteraction(s *suite, bin string, flags ...string) error {
	if err := disposableWindows(); err != nil {
		return err
	}
	args := []string{"powershell.exe", "-NoProfile", "-NonInteractive", "-STA", "-ExecutionPolicy", "Bypass", "-File", filepath.Join(s.root, "scripts", "tests", "mygo-desktop-windows.ps1"), "-Desktop", filepath.Join(bin, "dzc-desktop.exe")}
	return s.invoke(s.root, nil, append(args, flags...)...)
}
func windowsInteractions() []scenario {
	list := []scenario{{"desktop", "windows-installer", "windows", 13, windowsInstaller}, {"integration", "cli-shell", "windows", 5, cliCase(windowsShell)}, {"integration", "cli-nu", "windows", 5, cliCase(windowsNu)}, {"integration", "cli-tui", "windows", 6, cliCase(windowsTerminal)}}
	for _, item := range []struct {
		name string
		args []string
	}{
		{"paste", nil},
		{"drag", []string{"-FileDrag"}},
		{"main", []string{"-NativeMain"}},
		{"symbols", []string{"-NativeMain", "-Emoji"}},
		{"lifecycle", []string{"-Lifecycle"}},
		{"tray", []string{"-TrayPaste"}},
		{"rich", []string{"-RichPaste"}},
		{"quick", []string{"-QuickPasteInput"}},
		{"middle", []string{"-MiddleShortcut"}},
		{"recover", []string{"-RecoverService"}},
		{"wake", []string{"-WakeTiming"}},
		{"wallpaper", []string{"-WakeTiming", "-WakeBackground"}},
		{"elevation", []string{"-Elevation"}},
		{"installed-elevation", []string{"-InstalledElevation"}},
		{"disabled", []string{"-DisabledPanels"}},
		{"quit", []string{"-Quit"}},
		{"capture", []string{"-Capture"}},
		{"preview", []string{"-PinPreview"}},
	} {
		list = append(list, scenario{"desktop", "windows-" + item.name, "windows", 6, func(s *suite) error { return windowsInteraction(s, s.bin, item.args...) }})
	}
	for _, id := range []string{"service", "crash", "hook", "leases", "explorer"} {
		list = append(list, scenario{"desktop", "windows-" + id, "windows", 10, privateWindows(id)})
	}
	return list
}
