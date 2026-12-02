package historyhost

import (
	"context"
	"time"

	"github.com/qiyuanhuakai/dezirclip/clients/go/client"
	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
	desktopruntime "github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/internal/desktop/runtime"
)

// EventStream owns one window's subscription connection and borrows the dialer.
// The window closes it after the presentation's Watch has drained.
type EventStream struct {
	stream *desktopruntime.EventStream
}

func NewEventStream(dial func(context.Context) (*client.Client, error), onReconnect func(error), onRead func(context.Context, error)) *EventStream {
	return &EventStream{stream: desktopruntime.NewEventStream(dial, onReconnect, onRead)}
}

func (s *EventStream) Read(ctx context.Context, cursor *uint64) (protocol.EventsResult, error) {
	return s.stream.Read(ctx, cursor)
}

func (s *EventStream) Close() {
	s.stream.Close()
}

type ReadEvents func(context.Context, *uint64) (protocol.EventsResult, error)

// Watch reads the borrowed window event stream. A retired presentation allows
// one bounded read to drain because cancelling the transport would invalidate
// the window's original paste target. Deliver must post to its serial executor.
func Watch(presentation context.Context, cursor uint64, read ReadEvents, deliver func(protocol.EventsResult)) error {
	for presentation.Err() == nil {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(presentation), 5*time.Second)
		events, err := read(ctx, &cursor)
		cancel()
		if presentation.Err() != nil {
			return nil
		}
		if err != nil {
			return err
		}
		cursor = events.State.EventSequence
		if len(events.Events) > 0 || events.ResyncRequired {
			deliver(events)
		}
	}
	return nil
}
