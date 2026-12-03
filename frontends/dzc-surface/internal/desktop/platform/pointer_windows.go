package platform

import (
	"github.com/egoist/mygo"
	"golang.org/x/sys/windows"
)

var primaryButtonState = windows.NewLazySystemDLL("user32.dll").NewProc("GetAsyncKeyState")

func PrimaryPointerDown() bool {
	const leftMouseButton = 1
	state, _, _ := primaryButtonState.Call(leftMouseButton)
	return state&0x8000 != 0
}

func IsLayerShell(*mygo.Window) bool                                { return false }
func PointerOnWaylandSurface(*mygo.Window) bool                     { return false }
func CenterQuickPaste(window *mygo.Window)                          { window.Center() }
func ProbeLayerPointer(func(mygo.Point, mygo.Rectangle, bool)) bool { return false }
func RemapLayerTab(*mygo.Window, mygo.Rectangle)                    {}
func RestoreLayerKeyboardFocus(*mygo.Window)                        {}
func SupportsLayerOutput() bool                                     { return false }
func SupportsLayerPointerProbe() bool                               { return false }
func ShowLayerOutput(*mygo.Window, bool) bool                       { return false }

func SetHistoryBehindSelector(*mygo.Window, bool) {}
func SetHistoryBehindDialog(*mygo.Window, bool)   {}
