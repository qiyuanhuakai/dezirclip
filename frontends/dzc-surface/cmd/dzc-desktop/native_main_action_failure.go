package main

// A shortcut must not activate the clipboard window or steal the editor's
// focus. Only keep a reason until the next show, never content or a target.
type desktopActionFailure uint8

const (
	pasteShortcutFailure desktopActionFailure = iota + 1
	privacyShortcutFailure
	captureShortcutFailure
	macCaptureShortcutFailure
)

func (s *DesktopShell) reportActionFailure(n *nativeMain, reason desktopActionFailure) {
	s.pendingActionFailure = reason
	if n != nil && n.session != nil && n.window != nil && !n.window.IsDestroyed() && n.window.IsVisible() {
		s.showActionFailure(n)
		n.syncNativeView()
	}
}

func (s *DesktopShell) showActionFailure(n *nativeMain) {
	switch s.pendingActionFailure {
	case pasteShortcutFailure:
		n.notice = n.text("paste_shortcut_unconfirmed")
	case privacyShortcutFailure:
		n.notice = n.text("privacy_shortcut_unconfirmed")
	case captureShortcutFailure:
		n.notice = n.text("screenshot_failed")
	case macCaptureShortcutFailure:
		n.notice = n.text("mac_capture_failed")
	}
	s.pendingActionFailure = 0
}
