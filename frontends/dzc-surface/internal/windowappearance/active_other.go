//go:build !windows

package windowappearance

import "github.com/egoist/mygo"

func Active(_ *mygo.Window, theme string) bool { return Available(theme) }
