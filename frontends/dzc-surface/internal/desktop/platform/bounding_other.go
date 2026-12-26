//go:build !linux

package platform

import "github.com/egoist/mygo"

func SetFallbackShape(*mygo.Window, func() []mygo.Rectangle) {}
