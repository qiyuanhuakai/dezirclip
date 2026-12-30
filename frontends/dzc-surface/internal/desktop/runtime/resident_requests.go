package runtime

import (
	"bufio"
	"context"
	"errors"
	"io"
	"sync"
	"time"
)

// NewResidentScanner bounds frames in either direction. Updater notes and
// progress replies can exceed bufio.Scanner's default buffer.
func NewResidentScanner(input io.Reader) *bufio.Scanner {
	scanner := bufio.NewScanner(input)
	scanner.Buffer(nil, 2*1024*1024)
	return scanner
}

// ResidentRequests owns the one in-flight request on the inherited resident
// pipes. The desktop adapter owns wire encoding and unsolicited UI events.
type ResidentRequests[Reply any] struct {
	mu      sync.Mutex
	nextID  uint64
	pending *residentRequest[Reply]
	closed  bool
}

type residentRequest[Reply any] struct {
	id         uint64
	background bool
	reply      chan Reply
	finished   chan struct{}
}

func (r *ResidentRequests[Reply]) Exchange(ctx context.Context, operation string, deadline time.Duration, write func(uint64) error) (Reply, error) {
	var empty Reply
	if deadline > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, deadline)
		defer cancel()
	}
	call, err := r.begin(ctx, operation)
	if err != nil {
		return empty, err
	}
	defer func() {
		r.mu.Lock()
		defer r.mu.Unlock()
		if r.pending == call {
			r.retirePending()
		}
	}()
	if err := write(call.id); err != nil {
		return empty, err
	}
	select {
	case reply := <-call.reply:
		return reply, nil
	case <-ctx.Done():
		return empty, ctx.Err()
	case <-call.finished:
		// A complete frame may precede EOF before the request goroutine runs.
		select {
		case reply := <-call.reply:
			return reply, nil
		default:
			return empty, io.ErrClosedPipe
		}
	}
}

func (r *ResidentRequests[Reply]) begin(ctx context.Context, operation string) (*residentRequest[Reply], error) {
	background := operation == "update-check" || operation == "win-v-status"
	for {
		r.mu.Lock()
		if err := ctx.Err(); err != nil {
			r.mu.Unlock()
			return nil, err
		}
		if r.closed {
			r.mu.Unlock()
			return nil, io.ErrClosedPipe
		}
		if r.pending == nil {
			r.nextID++
			call := &residentRequest[Reply]{
				id: r.nextID, background: background,
				reply: make(chan Reply, 1), finished: make(chan struct{}),
			}
			r.pending = call
			r.mu.Unlock()
			return call, nil
		}
		// Each panel switch has its own optimistic setting. Two distinct
		// switches can be changed before the first acknowledgement arrives.
		// Serialize admission (within the original deadline), never resend
		// anything after a write, and leave capture's busy semantics intact.
		if operation != "native-panel" && !background && !r.pending.background {
			r.mu.Unlock()
			if operation == "capture" {
				return nil, errors.New("ScreenshotBusy")
			}
			return nil, errors.New("ResidentBusy")
		}
		// Wait before writing anything. A timed-out request is never replayed.
		finished := r.pending.finished
		r.mu.Unlock()
		select {
		case <-finished:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
}

func (r *ResidentRequests[Reply]) Accept(id uint64, reply Reply) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if call := r.pending; call != nil && call.id == id {
		select {
		case call.reply <- reply:
		default:
		}
	}
}

// Close releases reply and admission waiters when the input pipe ends.
func (r *ResidentRequests[Reply]) Close() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.closed = true
	if r.pending != nil {
		r.retirePending()
	}
}

func (r *ResidentRequests[Reply]) retirePending() {
	close(r.pending.finished)
	r.pending = nil
}
