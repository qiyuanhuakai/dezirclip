package main

import (
	"errors"
	"os"

	"golang.org/x/sys/windows"
)

// The resident created the pipe before starting the foreground renderer.
func grantResidentFocus() error {
	var pid uint32
	if err := windows.GetNamedPipeServerProcessId(windows.Handle(os.Stdout.Fd()), &pid); err != nil {
		return err
	}
	if pid == 0 || pid == ^uint32(0) || int(pid) != os.Getppid() {
		return errors.New("ResidentUnavailable")
	}
	ok, _, err := windows.NewLazySystemDLL("user32.dll").NewProc("AllowSetForegroundWindow").Call(uintptr(pid))
	if ok == 0 {
		return err
	}
	return nil
}

// WM_HOTKEY grants activation to the resident. Pass that right to the
// separate main renderer before sending the show request.
func grantMainFocus(pid int) error {
	if pid <= 0 {
		return errors.New("MainWindowUnavailable")
	}
	ok, _, err := windows.NewLazySystemDLL("user32.dll").NewProc("AllowSetForegroundWindow").Call(uintptr(pid))
	if ok == 0 {
		return err
	}
	return nil
}
