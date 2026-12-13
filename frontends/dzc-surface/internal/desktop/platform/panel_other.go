//go:build !darwin

package platform

import "github.com/egoist/mygo"

func configurePassivePanel(*mygo.Window) bool { return false }
