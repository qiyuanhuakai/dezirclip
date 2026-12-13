package platform

import (
	"golang.org/x/sys/windows"
)

var primaryButtonState = windows.NewLazySystemDLL("user32.dll").NewProc("GetAsyncKeyState")

func PrimaryPointerDown() bool {
	const leftMouseButton = 1
	state, _, _ := primaryButtonState.Call(leftMouseButton)
	return state&0x8000 != 0
}
