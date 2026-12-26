package main

import (
	"testing"
	"testing/synctest"
	"time"
)

func TestHiddenTrimCancelsEvenAfterCallbackWasQueued(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var policy hiddenTrim
		var tasks []func()
		trims := 0
		change := func(hidden bool) {
			policy.change(hidden, func(fn func()) { tasks = append(tasks, fn) }, func() { trims++ })
		}
		change(true)
		time.Sleep(time.Second)
		change(false)
		time.Sleep(2 * hiddenWorkingSetTrimDelay)
		synctest.Wait()
		if len(tasks) != 0 {
			t.Fatal("rapid hide and show must keep warm buffers")
		}
		change(true)
		time.Sleep(hiddenWorkingSetTrimDelay + time.Millisecond)
		synctest.Wait()
		if len(tasks) != 1 {
			t.Fatal("missing delayed trim")
		}
		change(false)
		change(true)
		tasks[0]()
		if trims != 0 {
			t.Fatal("stale callback trimmed a new session")
		}
		time.Sleep(5 * hiddenWorkingSetTrimDelay)
		synctest.Wait()
		if len(tasks) != 2 {
			t.Fatal("expected one trim per idle period")
		}
		tasks[1]()
		if trims != 1 || policy.timer != nil {
			t.Fatal("idle trim must retire its timer")
		}
	})
}
