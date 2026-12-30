//go:build !windows

package main

func (n *nativeMain) installShortcutInput() {}

func registerExtraShortcut(string, func()) (bool, error) { return false, nil }
func unregisterExtraShortcut(string) bool                { return false }

func needsWinVRecovery() bool                  { return false }
func startWinVRecovery(func()) (func(), error) { return nil, nil }
