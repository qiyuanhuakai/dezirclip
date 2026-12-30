package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"testing"
	"time"

	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/winv"
)

func TestProfileMoveSendsTheConfirmedHostToTheResident(t *testing.T) {
	child, resident := net.Pipe()
	defer child.Close()
	defer resident.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	deadline, _ := ctx.Deadline()
	if err := resident.SetReadDeadline(deadline); err != nil {
		t.Fatal(err)
	}
	shell := DesktopShell{resident: residentBridge{output: child}}
	type result struct {
		reconnect bool
		err       error
	}
	done := make(chan result, 1)
	go func() {
		reconnect, err := shell.MoveProfile(ctx, "/confirmed-directory", "original-host", 7)
		done <- result{reconnect, err}
	}()

	var request residentRequest
	if err := json.NewDecoder(resident).Decode(&request); err != nil {
		t.Fatal(err)
	}
	if request.Operation != "move-profile" || request.Instance != "original-host" ||
		request.Epoch != 7 || request.Directory != "/confirmed-directory" {
		t.Fatalf("move did not carry the original confirmation: %+v", request)
	}
	if _, err := shell.MoveProfile(ctx, "/other-directory", "different-host", 7); err == nil {
		t.Fatal("concurrent move was accepted")
	}
	reply, err := json.Marshal(residentReply{ID: request.ID, Success: true, Reconnect: true})
	if err != nil {
		t.Fatal(err)
	}
	shell.resident.accept(string(reply))
	if result := <-done; result.err != nil || !result.reconnect {
		t.Fatalf("committed move lost its restart receipt: %+v", result)
	}
}

// A late response after cancellation must not complete the next settings action.
func TestCaptureReplyBelongsToRequest(t *testing.T) {
	input, output := io.Pipe()
	defer input.Close()
	defer output.Close()
	shell := DesktopShell{resident: residentBridge{output: output}}
	decoder := json.NewDecoder(input)
	start := func(ctx context.Context, full bool) (residentRequest, <-chan error) {
		done := make(chan error, 1)
		go func() { done <- shell.Capture(ctx, full, "profile", 7) }()
		var request residentRequest
		if err := decoder.Decode(&request); err != nil {
			t.Fatal(err)
		}
		if request.ID == 0 || request.Full != full || request.Epoch != 7 || request.Instance != "profile" {
			t.Fatalf("wrong request: %+v", request)
		}
		return request, done
	}
	reply := func(id uint64, success bool) {
		data, err := json.Marshal(residentReply{ID: id, Success: success})
		if err != nil {
			t.Fatal(err)
		}
		shell.resident.accept(string(data))
	}
	ctx, cancel := context.WithCancel(t.Context())
	old, stopped := start(ctx, true)
	if err := shell.Capture(t.Context(), false, "profile", 7); err == nil {
		t.Fatal("parallel capture accepted")
	}
	cancel()
	if err := <-stopped; !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	current, done := start(t.Context(), false)
	if current.ID == old.ID {
		t.Fatal("capture ID reused")
	}
	reply(old.ID, true)
	reply(current.ID, false)
	if err := <-done; err == nil {
		t.Fatal("stale success masked a failure")
	}
	next, done := start(t.Context(), true)
	reply(next.ID, true)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

func TestWinVResidentRepliesDistinguishRepairAndRegistration(t *testing.T) {
	child, resident := net.Pipe()
	defer child.Close()
	defer resident.Close()
	if err := resident.SetReadDeadline(time.Now().Add(3 * time.Second)); err != nil {
		t.Fatal(err)
	}
	bridge := residentBridge{output: child}
	decoder := json.NewDecoder(resident)
	for _, failure := range []error{winv.ErrClaim, winv.ErrSystemChanged, nil} {
		var response residentReply
		done := make(chan error, 1)
		go func() {
			done <- bridge.exchange(t.Context(), residentRequest{Operation: "win-v-status", Instance: "fixture"}, time.Second, &response)
		}()
		var request residentRequest
		if err := decoder.Decode(&request); err != nil {
			t.Fatal(err)
		}
		reply := residentReply{ID: request.ID, Success: failure == nil, WinVEnabled: failure == nil}
		if failure != nil {
			reply.Error = failure.Error()
		}
		encoded, err := json.Marshal(reply)
		if err != nil {
			t.Fatal(err)
		}
		bridge.accept(string(encoded))
		if err := <-done; !errors.Is(err, failure) || response.WinVEnabled != (failure == nil) {
			t.Fatalf("expected %v, got %v with enabled=%t", failure, err, response.WinVEnabled)
		}
	}
}

func TestWinVStatusWaitsOnlyForReadinessAndHonorsCancellation(t *testing.T) {
	for _, mode := range []string{"ready", "cancel", "claim"} {
		t.Run(mode, func(t *testing.T) {
			child, resident := net.Pipe()
			defer child.Close()
			defer resident.Close()
			ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
			defer cancel()
			deadline, _ := ctx.Deadline()
			if err := resident.SetReadDeadline(deadline); err != nil {
				t.Fatal(err)
			}
			bridge := residentBridge{output: child}
			decoder := json.NewDecoder(resident)
			done := make(chan error, 1)
			go func() {
				enabled, err := bridge.winVStatus(ctx, "fixture", true)
				if enabled != (mode == "ready") {
					err = errors.New("unexpected Win+V status")
				}
				done <- err
			}()
			send := func(response residentReply) {
				t.Helper()
				var request residentRequest
				if err := decoder.Decode(&request); err != nil {
					t.Fatal(err)
				}
				if request.Operation != "win-v-status" || !request.Disabled || request.Instance != "fixture" {
					t.Fatal("expected only a status read for the original claim")
				}
				response.ID = request.ID
				data, err := json.Marshal(response)
				if err != nil {
					t.Fatal(err)
				}
				bridge.accept(string(data))
			}
			var want error
			switch mode {
			case "claim":
				want = winv.ErrClaim
				send(residentReply{Error: want.Error()})
			case "cancel":
				want = context.Canceled
				send(residentReply{Success: true, WinVRetryAfter: time.Minute})
				cancel()
			default:
				send(residentReply{Success: true, WinVRetryAfter: time.Millisecond})
				send(residentReply{Success: true, WinVEnabled: true})
			}
			if err := <-done; !errors.Is(err, want) {
				t.Fatalf("got %v, want %v", err, want)
			}
		})
	}
}

func TestResidentBackgroundRequestDoesNotRejectForegroundAction(t *testing.T) {
	for _, pair := range [][2]string{
		{"win-v-status", "main-hotkeys"}, {"main-hotkeys", "win-v-status"},
		{"update-check", "reset-settings"}, {"reset-settings", "update-check"},
		{"update-check", "install-update"}, {"install-update", "update-check"},
	} {
		t.Run(pair[0]+"/"+pair[1], func(t *testing.T) {
			input, output := io.Pipe()
			defer input.Close()
			defer output.Close()
			bridge := residentBridge{output: output}
			ctx, cancel := context.WithTimeout(t.Context(), time.Second)
			defer cancel()
			decoder := json.NewDecoder(input)
			first := make(chan error, 1)
			go func() { first <- bridge.send(ctx, residentRequest{Operation: pair[0]}, time.Second) }()
			var pending residentRequest
			if err := decoder.Decode(&pending); err != nil {
				t.Fatal(err)
			}
			if err := bridge.send(ctx, residentRequest{Operation: "update-check"}, time.Millisecond); !errors.Is(err, context.DeadlineExceeded) {
				t.Fatalf("queued appearance did not honor its deadline: %v", err)
			}
			next := make(chan error, 1)
			go func() { next <- bridge.send(ctx, residentRequest{Operation: pair[1]}, time.Second) }()
			select {
			case err := <-next:
				t.Fatalf("background sync rejected an overlapping action: %v", err)
			case <-time.After(20 * time.Millisecond):
			}
			answer := func(id uint64) {
				encoded, _ := json.Marshal(residentReply{ID: id, Success: true})
				bridge.accept(string(encoded))
			}
			answer(pending.ID)
			if err := <-first; err != nil {
				t.Fatal(err)
			}
			var following residentRequest
			if err := decoder.Decode(&following); err != nil {
				t.Fatal(err)
			}
			if following.Operation != pair[1] || following.ID != pending.ID+1 {
				t.Fatal(following)
			}
			answer(following.ID)
			if err := <-next; err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestResidentUpdateReplyRestoresCachedResult(t *testing.T) {
	input, output := io.Pipe()
	defer input.Close()
	defer output.Close()
	bridge := residentBridge{output: output}
	var response residentReply
	done := make(chan error, 1)
	go func() {
		request := residentRequest{Operation: "update-check", UpdateChannel: "preview"}
		done <- bridge.exchange(t.Context(), request, time.Second, &response)
	}()
	var request residentRequest
	if err := json.NewDecoder(input).Decode(&request); err != nil {
		t.Fatal(err)
	}
	if request.UpdateChannel != "preview" || request.UpdateNow {
		t.Fatalf("incorrect update read request: %+v", request)
	}
	now := time.Now()
	want := &nativeUpdateCheck{
		Result:  nativeUpdateResult{Channel: "preview", CurrentVersion: "1.0.1-beta.1", ChannelVersion: "1.0.1", Status: "available"},
		Checked: now,
	}
	progress := residentUpdateStatus{Progress: nativeInstallProgress{Phase: updateDownloading, Downloaded: 42, Total: 100}}
	payload, err := json.Marshal(residentReply{ID: request.ID, Success: true, UpdateCheck: want, UpdateStatus: &progress})
	if err != nil {
		t.Fatal(err)
	}
	reopened := nativeMain{}
	reopened.updater.Configure("preview", false)
	status := bridge.accept(string(payload)).UpdateStatus
	if status == nil {
		t.Fatal("a reopened main window did not receive the resident install status")
	}
	reopened.updater.ApplyInstallStatus(*status)
	state := reopened.updater.View()
	if !state.Installing() || state.Progress.Downloaded != 42 || state.Progress.Total != 100 {
		t.Fatal("resident installation progress was not restored")
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	got := response.UpdateCheck
	if !got.ValidFor("preview", "1.0.1-beta.1", now) || got.Result.ChannelVersion != "1.0.1" {
		t.Fatalf("valid update result did not survive the bridge: %+v", got)
	}
	if got.ValidFor("stable", "1.0.1-beta.1", now) || got.ValidFor("preview", "1.0.1", now) ||
		got.ValidFor("preview", "1.0.1-beta.1", now.Add(nativeUpdateInterval)) ||
		got.ValidFor("preview", "1.0.1-beta.1", now.Add(-time.Second)) {
		t.Fatal("restored a check outside its version, channel or time window")
	}
	event, err := json.Marshal(residentReply{UpdateStatus: &residentUpdateStatus{Failure: "update_install_failed"}})
	if err != nil {
		t.Fatal(err)
	}
	if status = bridge.accept(string(event)).UpdateStatus; status == nil {
		t.Fatal("the resident lost a failure after the original request disconnected")
	}
	reopened.updater.ApplyInstallStatus(*status)
	// Both messages are scheduled on the main window when it reopens.
	// The cached version check can arrive after the failed install.
	reopened.updater.ApplyCheck("preview", false, got)
	state = reopened.updater.View()
	if state.Result.ChannelVersion != "1.0.1" || state.Installing() ||
		state.InstallError == nil || state.InstallError.Error() != "update_install_failed" {
		t.Fatal("the reopened window did not clear progress and report the failure")
	}
}
