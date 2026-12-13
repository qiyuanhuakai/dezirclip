//go:build !windows && !darwin

package windowappearance

import "github.com/egoist/mygo"

func Apply(_ *mygo.Window, _, _ string, _ bool) error { return nil }
func SetRingFrame(_ *mygo.Window, _ bool) error       { return nil }
