package main

import (
	"context"
	"time"

	"github.com/qiyuanhuakai/dezirclip/clients/go/client"
	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/internal/desktop/platform"
)

// Keep the cursor across reconnects: a failed reset may complete on a later request.
func watchSettingsReset(ctx context.Context, owner *client.Client, reset, refresh, appearanceChanged, privacyChanged func()) {
	state := owner.Hello().State
	for ctx.Err() == nil {
		poll, cancel := context.WithTimeout(ctx, 7*time.Second)
		host, err := owner.DesktopConnection(poll)
		cancel()
		if err == nil {
			err = followSettingsReset(ctx, host, &state, reset, refresh, appearanceChanged, privacyChanged)
			host.Close()
		}
		if err == client.ErrProtocol {
			return
		}
		if err != nil {
			timer := time.NewTimer(time.Second)
			select {
			case <-ctx.Done():
				timer.Stop()
				return
			case <-timer.C:
			}
		}
	}
}

type settingsEventSource interface {
	Call(context.Context, protocol.Method, any, string, any) error
}

func followSettingsReset(ctx context.Context, host settingsEventSource, state *protocol.RuntimeState, reset, refresh, appearanceChanged, privacyChanged func()) error {
	for ctx.Err() == nil {
		poll, cancel := context.WithTimeout(ctx, 65*time.Second)
		wait, settingsOnly := uint16(60000), true
		var result protocol.EventsResult
		err := host.Call(poll, protocol.MethodEventsSubscribe, protocol.SubscribeParams{AfterSequence: state.EventSequence, WaitMs: &wait, SettingsOnly: &settingsOnly}, "EventsResult", &result)
		cancel()
		if err != nil {
			return err
		}
		if result.State.ServiceInstanceId != state.ServiceInstanceId {
			return client.ErrProtocol
		}
		changed, appearance, shortcuts := false, false, false
		for _, event := range result.Events {
			if event.Event == protocol.EventKindServiceStateChanged && event.Data.Status != nil {
				switch *event.Data.Status {
				case "application_settings_reset":
					changed = true
				case "view_settings_changed", "custom_themes_changed":
					appearance = true
				case "sequential_mode_changed":
					shortcuts = true
				case "PrivacyHotkeyChanged":
					shortcuts = shortcuts || platform.NativeWayland()
				}
			}
		}
		privacy := result.State.PrivacyEpoch != state.PrivacyEpoch
		*state = result.State
		if privacyChanged != nil && (privacy || result.ResyncRequired) && ctx.Err() == nil {
			privacyChanged()
		}
		if changed && ctx.Err() == nil {
			reset()
		} else if ctx.Err() == nil {
			if shortcuts || result.ResyncRequired {
				refresh()
			}
			if appearanceChanged != nil && (appearance || result.ResyncRequired) {
				appearanceChanged()
			}
		}
	}
	return ctx.Err()
}
