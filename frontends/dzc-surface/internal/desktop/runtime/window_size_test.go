package runtime

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestSaveWindowSizesFlushesLatestObservationOnClose(t *testing.T) {
	sizes := make(chan WindowSize, 2)
	sizes <- WindowSize{Width: 640, Height: 480}
	want := WindowSize{Width: 800, Height: 520}
	sizes <- want
	close(sizes)

	var last WindowSize
	SaveWindowSizes(sizes, func(_ context.Context, size WindowSize) error {
		last = size
		return nil
	})
	if last != want {
		t.Fatalf("persisted %+v instead of the final resize %+v", last, want)
	}
}

func TestSaveWindowSizesRetriesFailedWriteOnClose(t *testing.T) {
	sizes := make(chan WindowSize, 1)
	want := WindowSize{Width: 640, Height: 480}
	sizes <- want
	writes := make(chan WindowSize, 2)
	done := make(chan struct{})
	go func() {
		defer close(done)
		attempt := 0
		SaveWindowSizes(sizes, func(ctx context.Context, size WindowSize) error {
			attempt++
			writes <- size
			if attempt == 1 {
				return errors.New("Host was unavailable")
			}
			return ctx.Err()
		})
	}()
	select {
	case first := <-writes:
		if first != want {
			t.Errorf("first save was %+v, want %+v", first, want)
		}
	case <-time.After(2 * time.Second):
		t.Error("resize was not saved after the debounce")
	}
	close(sizes)
	<-done
	select {
	case retry := <-writes:
		if retry != want {
			t.Fatalf("close saved %+v, want %+v", retry, want)
		}
	default:
		t.Fatal("close did not retry the pending size")
	}
}
