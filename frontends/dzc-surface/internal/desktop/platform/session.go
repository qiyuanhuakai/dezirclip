package platform

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

func NativeWayland() bool {
	return runtime.GOOS == "linux" && (os.Getenv("WAYLAND_DISPLAY") != "" ||
		os.Getenv("WAYLAND_SOCKET") != "" || strings.EqualFold(os.Getenv("XDG_SESSION_TYPE"), "wayland"))
}

// SetDesktopEntryIdentity gives MyGo the installed desktop entry for direct
// launches and autostart. The executable in a Linux package is dzc-desktop,
// while the entry the Portal can resolve is DezirClip-MyGo.desktop.
func SetDesktopEntryIdentity() {
	if !NativeWayland() {
		return
	}
	const desktopEntry = "DezirClip-MyGo.desktop"
	for _, key := range []string{"GIO_LAUNCHED_DESKTOP_FILE", "BAMF_DESKTOP_FILE_HINT"} {
		if path := os.Getenv(key); path != "" {
			name := filepath.Base(path)
			if name == desktopEntry || strings.HasSuffix(name, "-"+desktopEntry) {
				_ = os.Setenv("GIO_LAUNCHED_DESKTOP_FILE", path)
				return
			}
		}
	}
	_ = os.Setenv("GIO_LAUNCHED_DESKTOP_FILE", desktopEntry)
}
