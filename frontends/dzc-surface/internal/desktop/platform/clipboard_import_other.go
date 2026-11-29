//go:build !linux

package platform

import (
	"errors"

	"github.com/egoist/mygo"
	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
)

func ReadForegroundClipboard(*mygo.Window) ([]protocol.ClipboardRepresentation, error) {
	return nil, errors.New("ClipboardForegroundUnavailable")
}
