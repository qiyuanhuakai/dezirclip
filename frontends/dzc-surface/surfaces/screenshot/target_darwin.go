package screenshot

import (
	"github.com/egoist/mygo"
	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
)

// The bundled host does not advertise screen capture.
func cursorTarget() (captureTarget, bool)                           { return captureTarget{}, false }
func (captureTarget) place(*mygo.Window, protocol.ScreenImage) bool { return false }
