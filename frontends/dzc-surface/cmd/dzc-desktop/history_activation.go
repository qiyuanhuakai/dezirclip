package main

import (
	"strconv"
	"time"
)

type historyActivation struct {
	window uintptr
	at     time.Time
}

func (observation *historyActivation) take(now time.Time) (*string, bool) {
	recorded := *observation
	*observation = historyActivation{}
	if recorded.at.IsZero() {
		return nil, true
	}
	age := now.Sub(recorded.at)
	if recorded.window == 0 || age < 0 || age > time.Second {
		return nil, false
	}
	expected := strconv.FormatUint(uint64(recorded.window), 10)
	return &expected, true
}
