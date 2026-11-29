package platform

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/ebitengine/purego"
)

// SetDesktopEntryIdentity runs before GTK initializes. Its Wayland app ID
// must match the installed StartupWMClass even when launched from a terminal
// or by the resident process. The portal needs the desktop entry separately.
func SetDesktopEntryIdentity() {
	if !NativeWayland() {
		return
	}
	// Keep GLib loaded so the name survives until GTK initializes.
	if glib, err := purego.Dlopen("libglib-2.0.so.0", purego.RTLD_NOW|purego.RTLD_LOCAL); err == nil {
		var setProgramName func(string)
		purego.RegisterLibFunc(&setProgramName, glib, "g_set_prgname")
		setProgramName("dezirclip-mygo")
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
