//go:build darwin || linux

package main

const hiddenWorkingSetTrimDelay = 0

func trimHiddenWorkingSet() {}

func setProcessMemoryBackground(bool) {}
