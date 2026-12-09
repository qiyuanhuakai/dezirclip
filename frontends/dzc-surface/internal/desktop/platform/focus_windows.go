package platform

import (
	"os"
	"unsafe"

	"github.com/egoist/mygo"
	"golang.org/x/sys/windows"
)

var focusUser32 = windows.NewLazySystemDLL("user32.dll")
var getForegroundWindow = focusUser32.NewProc("GetForegroundWindow")
var getWindowProcess = focusUser32.NewProc("GetWindowThreadProcessId")

// WindowFocused reports whether this window owns the foreground interaction.
func WindowFocused(w *mygo.Window) bool { return w.IsFocused() }

// ExternalForeground is a local observation used only to reject a changed
// selection. The Host supplies and validates the full window identity.
func ExternalForeground() uintptr {
	hwnd, _, _ := getForegroundWindow.Call()
	if hwnd == 0 {
		return 0
	}
	var pid uint32
	thread, _, _ := getWindowProcess.Call(hwnd, uintptr(unsafe.Pointer(&pid)))
	if thread == 0 || pid == 0 || pid == uint32(os.Getpid()) {
		return 0
	}
	return hwnd
}
