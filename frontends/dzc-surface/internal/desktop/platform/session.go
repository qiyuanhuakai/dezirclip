package platform

import (
	"os"
	"runtime"
	"strings"
)

func NativeWayland() bool {
	return runtime.GOOS == "linux" && (os.Getenv("WAYLAND_DISPLAY") != "" ||
		os.Getenv("WAYLAND_SOCKET") != "" || strings.EqualFold(os.Getenv("XDG_SESSION_TYPE"), "wayland"))
}
