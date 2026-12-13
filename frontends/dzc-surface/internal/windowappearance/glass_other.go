//go:build !darwin

package windowappearance

func SystemGlass(string) bool { return false }
