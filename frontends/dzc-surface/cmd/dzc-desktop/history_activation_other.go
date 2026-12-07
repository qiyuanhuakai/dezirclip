//go:build !windows

package main

func (n *nativeMain) installHistoryActivation() {}

func (n *nativeMain) takeHistoryActivation() (*string, bool) { return nil, true }

func historyForegroundWindow() uintptr { return 0 }
