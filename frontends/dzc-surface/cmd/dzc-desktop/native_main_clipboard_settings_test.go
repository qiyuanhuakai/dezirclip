package main

import (
	"errors"
	"testing"
)

func TestNativeStorageLimitMatchesServiceBounds(t *testing.T) {
	for input, expected := range map[string]string{
		"5": "50", "0052": "52", "99999": "99999", "100000": "99999",
		"9999999999999999999999999": "99999", "": "", "3.5": "", "-1": "",
	} {
		got, valid := nativeBoundedNumber(input, 50, 99999)
		if got != expected || valid != (expected != "") {
			t.Errorf("storage limit %q = %q, %t, want %q", input, got, valid, expected)
		}
	}
}

func TestNativeIdleDurationMatchesRendererBounds(t *testing.T) {
	for input, expected := range map[string]string{
		"000": "5", "5": "5", " 0060 ": "60", "3601": "3600", "92233720368547758080": "3600", "5.0": "",
	} {
		got, valid := nativeBoundedNumber(input, minIdleSeconds, maxIdleSeconds)
		if got != expected || valid != (expected != "") {
			t.Errorf("idle duration %q = %q, %t, want %q", input, got, valid, expected)
		}
	}
}

func TestNativePasteQueueEventsRetireReadsInFlight(t *testing.T) {
	count := nativeQueueCount{reading: true}
	token := count.events
	if count.observe("paste_queue_changed:0") {
		t.Fatal("an initial empty queue has no visible update")
	}
	if count.finishRead(token, 9, nil) {
		t.Fatal("a stale queue read requested a redraw")
	}
	if count.count != 0 || !count.known || count.reading || count.failed {
		t.Fatalf("stale status overrode the cleared queue: %+v", count)
	}
	token = count.events
	count.observe("paste_queue_changed:3")
	count.finishRead(token, 0, errors.New("stale read failure"))
	if count.count != 3 || !count.known || count.failed {
		t.Fatalf("stale read failure overrode the queued items: %+v", count)
	}
	count = nativeQueueCount{events: token + 1, reading: true}
	if !count.finishRead(token, 5, nil) || count.reading || count.known {
		t.Fatal("a resync should discard the older count and schedule a new read")
	}
	count.clearing, count.clearFailed = true, true
	if !count.observe("paste_queue_changed:0") || !count.clearing || count.clearFailed {
		t.Fatalf("queue event did not clear the inline error while retaining the pending action: %+v", count)
	}
}
