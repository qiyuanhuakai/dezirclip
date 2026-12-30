package quickpaste

import (
	"context"
	"errors"
	"testing"

	"github.com/qiyuanhuakai/dezirclip/clients/go/client"
	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
)

type testDisplay struct {
	id                string
	pref              protocol.QuickPreferences
	readErr, grantErr error
	trace             string
}

func (d *testDisplay) Call(_ context.Context, method protocol.Method, _ any, _ string, out any) error {
	switch method {
	case protocol.MethodDesktopQuickPreferences:
		d.trace += "read "
		if err := d.readErr; err != nil {
			d.readErr = nil
			return err
		}
		*out.(*protocol.QuickPreferences) = d.pref
	case protocol.MethodDesktopWindowTarget:
		d.trace += "target "
	default:
		panic("unexpected request during quick paste activation")
	}
	return nil
}

func (d *testDisplay) Hello() protocol.HelloResult {
	return protocol.HelloResult{State: protocol.RuntimeState{ServiceInstanceId: d.id}}
}

func (d *testDisplay) BeginQuickPaste(_ context.Context, state protocol.RuntimeState) (protocol.QuickTicket, error) {
	d.trace += "begin "
	if state.ServiceInstanceId != d.id {
		panic("grant was requested with another connection's identity")
	}
	if d.grantErr != nil {
		return protocol.QuickTicket{}, d.grantErr
	}
	return protocol.QuickTicket{Token: d.id}, nil
}

func (d *testDisplay) Close() error { d.trace += "close "; return nil }

func TestAcquireDisplayKeepsOnlyTheGrantedStream(t *testing.T) {
	ring := "ring"
	p := protocol.QuickPreferences{Enabled: true, Hotkey: "Alt+C", Layout: &ring}
	busy := &client.RemoteError{Code: protocol.WireErrorCodeBusy}
	for _, tc := range []struct {
		name, key string
		wayland   bool
		session   testDisplay
		trace     string
		granted   bool
		failure   error
	}{
		{"tray", "", false, testDisplay{pref: p}, "read begin ", true, nil},
		{"Wayland", "Alt+C", true, testDisplay{pref: p}, "read target begin ", true, nil},
		{"busy preference", "", false, testDisplay{pref: p, readErr: busy}, "read read begin ", true, nil},
		{"disabled", "", false, testDisplay{}, "read close ", false, nil},
		{"obsolete hotkey", "Alt+X", true, testDisplay{pref: p}, "read close ", false, nil},
		{"interrupted read", "", false, testDisplay{readErr: context.Canceled}, "read close ", false, context.Canceled},
		{"unknown result", "", false, testDisplay{pref: p, grantErr: context.DeadlineExceeded}, "read begin close ", false, context.DeadlineExceeded},
		{"busy grant", "", false, testDisplay{pref: p, grantErr: busy}, "read begin close ", false, busy},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := &tc.session
			d.id = "current"
			calls := 0
			got, stream, ticket, err := acquireDisplay(t.Context(), func(context.Context) (*testDisplay, error) {
				calls++
				if calls > 1 {
					t.Fatal("unexpected reconnection")
				}
				return d, nil
			}, tc.key, tc.wayland)
			if !errors.Is(err, tc.failure) || d.trace != tc.trace || calls != 1 {
				t.Fatalf("calls=%d trace=%q err=%v", calls, d.trace, err)
			}
			if tc.granted {
				if stream != d || ticket.Token != d.id || got.Layout == nil || *got.Layout != ring {
					t.Fatal("lost the authenticated stream, its ticket or the selected layout")
				}
			} else if stream != nil || ticket.Token != "" {
				t.Fatal("retained a rejected display")
			}
		})
	}
}

func TestAcquireDisplayBoundsStaleStateRecovery(t *testing.T) {
	rejected := &client.RemoteError{Code: protocol.WireErrorCodeHistoryRevisionChanged}
	var streams []*testDisplay
	_, stream, ticket, err := acquireDisplay(t.Context(), func(context.Context) (*testDisplay, error) {
		if len(streams) == 2 {
			t.Fatal("retried more than once")
		}
		d := &testDisplay{pref: protocol.QuickPreferences{Enabled: true}, grantErr: rejected}
		streams = append(streams, d)
		return d, nil
	}, "", false)
	if !errors.Is(err, rejected) || stream != nil || ticket.Token != "" || len(streams) != 2 {
		t.Fatal("unexpected outcome after two stale display attempts")
	}
	for _, d := range streams {
		if d.trace != "read begin close " {
			t.Fatalf("missing cleanup: %q", d.trace)
		}
	}
}

func TestAcquireDisplayReauthorizesOnlyAfterExplicitRejection(t *testing.T) {
	for _, changed := range []bool{false, true} {
		p := protocol.QuickPreferences{Enabled: true, Hotkey: "Alt+C"}
		previous := &testDisplay{id: "previous", pref: p, grantErr: &client.RemoteError{Code: protocol.WireErrorCodePrivacyEpochChanged}}
		current := &testDisplay{id: "current", pref: p}
		if changed {
			current.pref.Hotkey = "Alt+X"
		}
		queue := []*testDisplay{previous, current}
		_, stream, ticket, err := acquireDisplay(t.Context(), func(context.Context) (*testDisplay, error) {
			next := queue[0]
			queue = queue[1:]
			return next, nil
		}, "Alt+C", false)
		if err != nil || previous.trace != "read begin close " || len(queue) != 0 {
			t.Fatalf("retiring the first session: %q %v", previous.trace, err)
		}
		if changed {
			if stream != nil || ticket.Token != "" || current.trace != "read close " {
				t.Fatal("opened with a retired shortcut")
			}
		} else if stream != current || ticket.Token != "current" || current.trace != "read begin " {
			t.Fatal("did not use the newly authorized stream")
		}
	}
}
