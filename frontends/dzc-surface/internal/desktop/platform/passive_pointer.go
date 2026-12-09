package platform

import (
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// EnablePassivePointer is available through the pinned Windows toolkit patch.
// Other backends keep their normal compositor focus policies.
func EnablePassivePointer(w *mygo.Window) bool {
	pointer, ok := any(w).(interface{ SetPassivePointer() bool })
	return ok && pointer.SetPassivePointer()
}

// FocusEditablePointer is attached only to an editable control. An explicit
// primary press requests real window focus before the control handles input.
func FocusEditablePointer(w *mygo.Window, event ui.PointerEvent) {
	if event.Kind == ui.PointerPress && event.Button == 0 && w != nil && w.IsVisible() && !w.IsFocused() {
		w.Focus()
	}
}
