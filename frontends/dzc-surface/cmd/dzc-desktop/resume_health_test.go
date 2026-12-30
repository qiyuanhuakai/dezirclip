package main

import (
	"context"
	"errors"
	"io"
	"os"
	"testing"
	"testing/synctest"
	"time"

	"github.com/qiyuanhuakai/dezirclip/clients/go/client"
	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
)

func TestHiddenMainAuthorizesOneWakeAcrossIdleServiceFailures(t *testing.T) {
	for _, tc := range []struct {
		name  string
		first error
		calls int
	}{
		{"healthy", nil, 1},
		{"cold start", context.DeadlineExceeded, 2},
		{"pipe timeout", os.ErrDeadlineExceeded, 2},
		{"pipe expired", io.ErrClosedPipe, 2},
		{"busy", &client.RemoteError{Code: protocol.WireErrorCodeBusy}, 2},
		{"unavailable", &client.RemoteError{Code: protocol.WireErrorCodeUnavailable}, 2},
		{"permission denied", &client.RemoteError{Code: protocol.WireErrorCodePermissionDenied}, 1},
		{"protocol rejected", client.ErrProtocol, 1},
		{"cancelled", context.Canceled, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				var s DesktopShell
				s.lifecycle.BeginIdle()
				request := s.lifecycle.BeginResume(true, false)
				count := 0
				ok, err := s.authorizeResume(t.Context(), request, "host", 3, func(probe context.Context, state *protocol.RuntimeState) error {
					count++
					if count == 1 && tc.first != nil {
						if tc.first == context.DeadlineExceeded {
							<-probe.Done()
						}
						return tc.first
					}
					state.ServiceInstanceId, state.PrivacyEpoch = "host", 3
					return nil
				})
				want := tc.calls > 1 || tc.first == nil
				if ok != want || (err == nil) != want || count != tc.calls {
					t.Fatalf("authorized=%t err=%v calls=%d", ok, err, count)
				}
				if ok {
					if _, accepted := s.lifecycle.CompleteResume(request); !accepted {
						t.Fatal("first wake needed another key")
					}
					if _, accepted := s.lifecycle.CompleteResume(request); accepted {
						t.Fatal("duplicate display")
					}
				}
			})
		})
	}
}

func TestWakeHealthNeverPublishesAnExpiredFrame(t *testing.T) {
	for _, change := range []string{"hide", "supersede", "session", "host", "privacy", "exhausted", "deadline"} {
		t.Run(change, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				var s DesktopShell
				request := s.lifecycle.BeginResume(true, false)
				ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
				defer cancel()
				calls, want := 0, 1
				ok, err := s.authorizeResume(ctx, request, "host", 3, func(probe context.Context, state *protocol.RuntimeState) error {
					calls++
					state.ServiceInstanceId, state.PrivacyEpoch = "host", 3
					switch change {
					case "hide":
						s.lifecycle.CancelResume()
					case "supersede":
						s.lifecycle.BeginResume(false, true)
					case "session":
						cancel()
					case "host":
						state.ServiceInstanceId = "new"
					case "privacy":
						state.PrivacyEpoch++
					case "exhausted", "deadline":
						want = 3
						if change == "deadline" {
							<-probe.Done()
							return probe.Err()
						}
						return io.EOF
					}
					return nil
				})
				if ok || calls != want || errors.Is(err, errResumeStateChanged) != (change == "host" || change == "privacy") {
					t.Fatalf("authorized=%t err=%v calls=%d", ok, err, calls)
				}
				if change == "deadline" && !errors.Is(err, context.DeadlineExceeded) {
					t.Fatalf("ignored wake deadline: %v", err)
				}
			})
		})
	}
}

func TestHiddenMainReturnsToIdleAfterRejectedWake(t *testing.T) {
	for _, docked := range []bool{false, true} {
		var s DesktopShell
		s.dock.hidden = docked
		retired, readDelay, background := false, false, false
		s.idleCloseDelay = func() (time.Duration, bool) {
			if retired || docked {
				t.Fatal("read settings after retirement or armed destruction for a docked window")
			}
			readDelay = true
			return 0, true
		}
		s.refreshMemory = func() {
			background = retired && s.lifecycle.PendingResume() == 0
		}
		token := s.lifecycle.AcceptWake(func(run func()) { run() })
		s.lifecycle.BeginResume(false, docked)
		s.lifecycle.CancelResume()
		s.enterMainIdle(nil, func() { retired = true })
		wantDelay := !docked
		if !background || readDelay != wantDelay || s.lifecycle.AcceptsWake(token) || s.dock.hidden != docked {
			t.Fatalf("docked=%t background=%t readDelay=%t", docked, background, readDelay)
		}
		next := s.lifecycle.BeginResume(false, docked)
		if fromDock, accepted := s.lifecycle.CompleteResume(next); !accepted || fromDock != docked {
			t.Fatal("failed wake prevented the next shortcut")
		}
	}
}
