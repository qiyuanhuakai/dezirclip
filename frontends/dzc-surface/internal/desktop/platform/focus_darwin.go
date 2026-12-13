package platform

import (
	"github.com/ebitengine/purego/objc"
	"github.com/egoist/mygo"
)

// AppKit normally gives a panel keyboard focus on any mouse down. Keep the
// active editor until the user clicks a text field or opens a keyboard dialog.
func configurePassivePanel(w *mygo.Window) bool {
	if w == nil {
		return false
	}
	if panel, ok := any(w).(interface{ SetPassivePanel() bool }); ok {
		return panel.SetPassivePanel()
	}
	// A developer running the stock toolkit still gets AppKit's best effort.
	panel := objc.ID(w.NativeHandle())
	if panel != 0 && objc.Send[bool](panel, objc.RegisterName("isKindOfClass:"), objc.GetClass("NSPanel")) {
		panel.Send(objc.RegisterName("setBecomesKeyOnlyIfNeeded:"), true)
		return true
	}
	return false
}

func PrimaryPointerDown() bool {
	return objc.Send[uintptr](objc.ID(objc.GetClass("NSEvent")), objc.RegisterName("pressedMouseButtons"))&1 != 0
}
func TrayOwnsFocus() bool                     { return false }
func ExternalForeground(*mygo.Window) uintptr { return 0 }
func WindowFocused(w *mygo.Window) bool       { return w != nil && w.IsFocused() }
