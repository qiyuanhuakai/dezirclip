//go:build !windows && !darwin

package windowappearance

import "github.com/egoist/mygo"

// Available reports whether this shell has a native compositor implementation.
func Available(_ string) bool { return false }

func Apply(_ *mygo.Window, _, _ string, _ bool) error { return nil }
func SetRingFrame(_ *mygo.Window, _ bool) error       { return nil }
