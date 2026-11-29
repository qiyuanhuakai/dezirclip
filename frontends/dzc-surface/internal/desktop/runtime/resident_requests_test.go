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
