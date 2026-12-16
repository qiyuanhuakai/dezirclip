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

// ReleasePanelKey returns the nonactivating panel's keyboard grab. orderBack:
// alone can leave a floating panel key. Reorder it without activation in one
// AppKit turn so pinned history stays visible and the MyGo session stays live.
func ReleasePanelKey(w *mygo.Window) bool {
	if w == nil || !w.IsVisible() {
		return false
	}
	if !w.IsFocused() {
		return true
	}
	panel := objc.ID(w.NativeHandle())
	if panel == 0 || !w.IsPanel() {
		return false
	}
	panel.Send(objc.RegisterName("orderOut:"), uintptr(0))
	panel.Send(objc.RegisterName("orderFront:"), uintptr(0))
	return !w.IsFocused() && w.IsVisible()
}
