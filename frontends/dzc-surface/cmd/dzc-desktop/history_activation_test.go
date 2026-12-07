package main

import (
	"testing"
	"time"
)

func TestHistoryActivationIsConsumedOnceAndRejectsAnInvalidOrExpiredSample(t *testing.T) {
	now := time.Unix(42, 0)
	for _, scenario := range []struct {
		name       string
		sample     historyActivation
		expected   string
		admissible bool
	}{
		{name: "none", admissible: true},
		{name: "foreground before activation", sample: historyActivation{window: 22, at: now}, expected: "22", admissible: true},
		{name: "invalid foreground", sample: historyActivation{at: now}},
		{name: "expired foreground", sample: historyActivation{window: 22, at: now.Add(-time.Second - 1)}},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			handle, admissible := scenario.sample.take(now)
			value := ""
			if handle != nil {
				value = *handle
			}
			if value != scenario.expected || admissible != scenario.admissible {
				t.Fatalf("unexpected activation constraint: %q admissible=%v", value, admissible)
			}
			if handle, admissible := scenario.sample.take(now); handle != nil || !admissible {
				t.Fatal("a second selection reused the activation sample")
			}
		})
	}
}
