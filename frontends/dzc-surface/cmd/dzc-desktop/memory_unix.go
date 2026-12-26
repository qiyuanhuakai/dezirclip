//go:build darwin || linux

package main

import "runtime/debug"

// The normal Go scavenger may keep the previous rows and image buffers
// resident for minutes in an idle renderer. Return unused pages once after
// the surface caches have cooled. Never run a full GC on the UI thread.
func trimHiddenWorkingSet() { go debug.FreeOSMemory() }

func setProcessMemoryBackground(bool) {}
