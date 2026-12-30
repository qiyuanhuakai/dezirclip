package quickpaste

import (
	"context"
	"errors"
	"fmt"

	"github.com/qiyuanhuakai/dezirclip/clients/go/client"
	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
)

type displaySession interface {
	Call(context.Context, protocol.Method, any, string, any) error
	Hello() protocol.HelloResult
	BeginQuickPaste(context.Context, protocol.RuntimeState) (protocol.QuickTicket, error)
	Close() error
}

func readPreferences(ctx context.Context, call func(context.Context, protocol.Method, any, string, any) error) (protocol.QuickPreferences, error) {
	var pref protocol.QuickPreferences
	read := func() error {
		return call(ctx, protocol.MethodDesktopQuickPreferences, protocol.EmptyParams{}, "QuickPreferences", &pref)
	}
	err := read()
	var remote *client.RemoteError
	if errors.As(err, &remote) && remote.Code == protocol.WireErrorCodeBusy {
		err = read()
	}
	return pref, err
}

// The preferences and the display grant are serial steps of the same opening.
// Use one freshly authenticated stream for both. Only a successful display
// owns the stream afterwards. Observers and subsequent openings never share it.
func acquireDisplay[S displaySession](ctx context.Context, connect func(context.Context) (S, error), shortcut string, captureTarget bool) (protocol.QuickPreferences, S, protocol.QuickTicket, error) {
	var none S
	var empty protocol.QuickTicket
	for attempt := 0; ; attempt++ {
		host, err := connect(ctx)
		if err != nil {
			return protocol.QuickPreferences{}, none, empty, fmt.Errorf("connect: %w", err)
		}
		pref, err := readPreferences(ctx, host.Call)
		if err != nil {
			host.Close()
			return pref, none, empty, fmt.Errorf("preferences: %w", err)
		}
		if !pref.Enabled || shortcut != "" && pref.Hotkey != shortcut {
			host.Close()
			return pref, none, empty, nil
		}
		if captureTarget {
			var captured protocol.OperationResult
			_ = host.Call(ctx, protocol.MethodDesktopWindowTarget, protocol.WindowTargetParams{}, "OperationResult", &captured)
		}
		ticket, err := host.BeginQuickPaste(ctx, host.Hello().State)
		if err == nil {
			return pref, host, ticket, nil
		}
		host.Close()
		// Only an explicit stale-state rejection guarantees no ticket was
		// issued. Recheck the binding and layout on the replacement stream.
		var remote *client.RemoteError
		if attempt != 0 || !errors.As(err, &remote) ||
			(remote.Code != protocol.WireErrorCodeHistoryRevisionChanged && remote.Code != protocol.WireErrorCodePrivacyEpochChanged) {
			return pref, none, empty, fmt.Errorf("begin: %w", err)
		}
	}
}
