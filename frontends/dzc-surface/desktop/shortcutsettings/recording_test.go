package shortcutsettings

import (
	"context"
	"errors"
	"slices"
	"testing"
)

func TestRecordingStopsBeforeReturningAChord(t *testing.T) {
	var sequence []string
	chord, err := Record(t.Context(), func(enabled bool) error {
		if enabled {
			sequence = append(sequence, "start")
		} else {
			sequence = append(sequence, "stop")
		}
		return nil
	}, func(context.Context) string {
		sequence = append(sequence, "capture")
		return "F8"
	})
	if chord != "F8" || err != nil || !slices.Equal(sequence, []string{"start", "capture", "stop"}) {
		t.Fatalf("unexpected sequence %v, chord %q, error %v", sequence, chord, err)
	}
}

func TestRecordingClosesWhenPresentationEndsDuringStart(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	var calls []bool
	chord, err := Record(ctx, func(enabled bool) error {
		calls = append(calls, enabled)
		if enabled {
			cancel()
		}
		return nil
	}, func(context.Context) string {
		t.Fatal("a closed presentation started capturing input")
		return ""
	})
	if chord != "" || err != nil || !slices.Equal(calls, []bool{true, false}) {
		t.Fatalf("expected cleanup of a cancelled start, got %v, chord %q, error %v", calls, chord, err)
	}
}

func TestRecordingClosesAfterFailedStart(t *testing.T) {
	lost := errors.New("start acknowledgement lost")
	var calls []bool
	chord, err := Record(t.Context(), func(enabled bool) error {
		calls = append(calls, enabled)
		if enabled {
			return lost
		}
		return nil
	}, func(context.Context) string {
		t.Fatal("recording started without an acknowledgement")
		return ""
	})
	if chord != "" || !errors.Is(err, lost) || !slices.Equal(calls, []bool{true, false}) {
		t.Fatalf("expected cleanup of a failed start, got %v, chord %q, error %v", calls, chord, err)
	}
}

func TestRecordingWithholdsTheChordWhenCleanupFails(t *testing.T) {
	busy := errors.New("stop acknowledgement lost")
	chord, err := Record(t.Context(), func(enabled bool) error {
		if !enabled {
			return busy
		}
		return nil
	}, func(context.Context) string {
		return "F8"
	})
	if chord != "" || !errors.Is(err, busy) {
		t.Fatalf("wanted no chord and the cleanup error, got %q and %v", chord, err)
	}
}
