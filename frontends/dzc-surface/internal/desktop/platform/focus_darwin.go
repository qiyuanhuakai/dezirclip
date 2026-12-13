package platform

import "github.com/egoist/mygo"

func PrimaryPointerDown() bool                { return false }
func TrayOwnsFocus() bool                     { return false }
func ExternalForeground(*mygo.Window) uintptr { return 0 }
func WindowFocused(w *mygo.Window) bool       { return w != nil && w.IsFocused() }
