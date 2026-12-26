package runtime

import (
	"context"
	"errors"
	"io"
	"testing"
	"time"
)

func TestResidentPipeCloseReleasesOutstandingAndQueuedCommands(t *testing.T) {
	var requests ResidentRequests[string]
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	active := make(chan error, 1)
	written := make(chan struct{})
	go func() {
		_, err := requests.Exchange(ctx, "capture", 0, func(uint64) error {
			close(written)
			return nil
		})
		active <- err
	}()
	select {
	case <-written:
	case <-ctx.Done():
		t.Fatal("active request never reached the pipe")
	}
	following := make(chan error, 1)
	go func() {
		_, err := requests.Exchange(ctx, "update-check", 0, func(uint64) error {
			return errors.New("queued request wrote after the pipe closed")
		})
		following <- err
	}()
	requests.Close()
	for _, result := range []<-chan error{active, following} {
		if err := <-result; !errors.Is(err, io.ErrClosedPipe) {
			t.Fatalf("pipe closure returned %v", err)
		}
	}
	requests.Close()
}

func TestResidentPipePreservesReplyDecodedJustBeforeEOF(t *testing.T) {
	var requests ResidentRequests[string]
	reply, err := requests.Exchange(t.Context(), "move-profile", 0, func(id uint64) error {
		requests.Accept(id+1, "wrong reply")
		requests.Accept(id, "reconnect")
		requests.Close()
		return nil
	})
	if err != nil || reply != "reconnect" {
		t.Fatalf("last complete frame before EOF was lost: %q, %v", reply, err)
	}
}

func TestNativePanelRequestsWaitBeforeWritingAndNeverRetry(t *testing.T) {
	var r ResidentRequests[string]
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	first, err := r.begin(ctx, "native-panel")
	if err != nil {
		t.Fatal(err)
	}
	if _, e := r.begin(ctx, "capture"); e == nil || e.Error() != "ScreenshotBusy" {
		t.Fatalf("capture should not queue: %v", e)
	}
	_, err = r.Exchange(ctx, "native-panel", 5*time.Millisecond, func(uint64) error {
		t.Fatal("expired request reached the pipe")
		return nil
	})
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("waiting request: %v", err)
	}
	done := make(chan error, 1)
	writes := 0
	go func() {
		result, err := r.Exchange(ctx, "native-panel", 0, func(id uint64) error {
			writes++
			if id <= first.id {
				return errors.New("reused an admitted request")
			}
			r.Accept(first.id, "stale")
			r.Accept(id, "second")
			return nil
		})
		if err == nil && result != "second" {
			err = errors.New("stale acknowledgement")
		}
		done <- err
	}()
	r.mu.Lock()
	r.retirePending()
	r.mu.Unlock()
	if err := <-done; err != nil || writes != 1 {
		t.Fatalf("writes=%d result=%v", writes, err)
	}
}
