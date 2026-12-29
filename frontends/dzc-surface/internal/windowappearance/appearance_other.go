//go:build !windows && !darwin

package windowappearance

import "github.com/egoist/mygo"

// Available reports whether this shell has a native compositor implementation.
func Available(_ string) bool { return false }

func updateGlass(_ *mygo.Window, _ int) {}

func Apply(_ *mygo.Window, _ Frame, _ string, _ bool) error { return nil }
func SetCustomFrame(_ *mygo.Window, _ bool) error           { return nil }
