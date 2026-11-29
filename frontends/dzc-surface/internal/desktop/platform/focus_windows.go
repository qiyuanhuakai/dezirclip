package platform

import "github.com/egoist/mygo"

// WindowFocused reports whether this window owns the foreground interaction.
func WindowFocused(w *mygo.Window) bool { return w.IsFocused() }
