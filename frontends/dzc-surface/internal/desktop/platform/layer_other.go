//go:build !linux

package platform

import "github.com/egoist/mygo"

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
