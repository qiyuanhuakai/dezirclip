package main

import (
	"context"
	"errors"
	"testing"

	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
)

func TestSilentStartRequiresAnExplicitPreference(t *testing.T) {
	for _, settings := range []map[string]string{nil, {}, {"app.silent_start": "false"}, {"app.silent_start": "true"}} {
		want := settings["app.silent_start"] == "true"
		if silentStartEnabled(settings) != want {
			t.Fatalf("unexpected launch policy for %v", settings)
		}
		n := &nativeMain{preferences: settings}
		if n.displayedToggle(protocol.SettingSilentStart, protocol.SettingSilentStartSeedDefault) != want {
			t.Fatalf("Silent Start switch disagrees with launch policy for %v", settings)
		}
	}
}

type resetEventFixture func(protocol.SubscribeParams, *protocol.EventsResult) error

func (f resetEventFixture) Call(_ context.Context, method protocol.Method, params any, schema string, output any) error {
	if method != protocol.MethodEventsSubscribe || schema != "EventsResult" {
		panic("unexpected request")
	}
	return f(params.(protocol.SubscribeParams), output.(*protocol.EventsResult))
}

func TestSettingsResetWatchRetainsCursorAfterBusyAndRebuildsOnCompletion(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	state := protocol.RuntimeState{ServiceInstanceId: "original", EventSequence: 12}
	busy := errors.New("Busy")
	failure := resetEventFixture(func(params protocol.SubscribeParams, _ *protocol.EventsResult) error {
		if params.AfterSequence != 12 || params.WaitMs == nil || *params.WaitMs != 60000 ||
			params.SettingsOnly == nil || !*params.SettingsOnly {
			t.Fatal(params)
		}
		return busy
	})
	if err := followSettingsReset(ctx, failure, &state, func() { t.Fatal("premature rebuild") }, func() { t.Fatal("premature refresh") }, nil, nil); err != busy {
		t.Fatal(err)
	}
	completed := "application_settings_reset"
	resumed := resetEventFixture(func(params protocol.SubscribeParams, result *protocol.EventsResult) error {
		if params.AfterSequence != 12 {
			t.Fatal("lost recovery cursor", params)
		}
		result.State = protocol.RuntimeState{ServiceInstanceId: "original", EventSequence: 16}
		result.Events = []protocol.Event{{Event: protocol.EventKindServiceStateChanged, Data: protocol.EventData{Status: &completed}}}
		return nil
	})
	calls := 0
	err := followSettingsReset(ctx, resumed, &state, func() { calls++; cancel() }, func() { t.Fatal("unexpected refresh") }, nil, nil)
	if !errors.Is(err, context.Canceled) || calls != 1 || state.EventSequence != 16 {
		t.Fatalf("state=%v calls=%d err=%v", state, calls, err)
	}
}

func TestSettingsEventGapRefreshesClaimsWithoutRestartingTheMainWindow(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	state := protocol.RuntimeState{ServiceInstanceId: "original", EventSequence: 12}
	source := resetEventFixture(func(_ protocol.SubscribeParams, result *protocol.EventsResult) error {
		result.State = protocol.RuntimeState{ServiceInstanceId: "original", EventSequence: 500}
		result.ResyncRequired = true
		return nil
	})
	refreshes := 0
	err := followSettingsReset(ctx, source, &state, func() { t.Fatal("history burst restarted main window") }, func() { refreshes++; cancel() }, nil, nil)
	if !errors.Is(err, context.Canceled) || refreshes != 1 || state.EventSequence != 500 {
		t.Fatalf("state=%v refreshes=%d err=%v", state, refreshes, err)
	}
}

func TestSequentialModeRefreshesResidentShortcutClaims(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	state := protocol.RuntimeState{ServiceInstanceId: "original", EventSequence: 12}
	status := "sequential_mode_changed"
	source := resetEventFixture(func(_ protocol.SubscribeParams, result *protocol.EventsResult) error {
		result.State = protocol.RuntimeState{ServiceInstanceId: "original", EventSequence: 13}
		result.Events = []protocol.Event{{Event: protocol.EventKindServiceStateChanged, Data: protocol.EventData{Status: &status}}}
		return nil
	})
	calls := 0
	err := followSettingsReset(ctx, source, &state, func() { t.Fatal("sequential mode restarted the window") },
		func() { calls++; cancel() }, nil, nil)
	if !errors.Is(err, context.Canceled) || calls != 1 {
		t.Fatalf("calls=%d err=%v", calls, err)
	}
}

func TestSettingsWatchRefreshesResidentAppearanceOncePerBatch(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	state := protocol.RuntimeState{ServiceInstanceId: "original", EventSequence: 12}
	view, custom := "view_settings_changed", "custom_themes_changed"
	source := resetEventFixture(func(_ protocol.SubscribeParams, result *protocol.EventsResult) error {
		result.State = protocol.RuntimeState{ServiceInstanceId: "original", EventSequence: 14}
		result.Events = []protocol.Event{
			{Event: protocol.EventKindServiceStateChanged, Data: protocol.EventData{Status: &view}},
			{Event: protocol.EventKindServiceStateChanged, Data: protocol.EventData{Status: &custom}},
		}
		return nil
	})
	refreshes := 0
	err := followSettingsReset(ctx, source, &state, func() { t.Fatal("appearance change restarted the window") },
		func() { t.Fatal("appearance change re-registered shortcuts") }, func() { refreshes++; cancel() }, nil)
	if !errors.Is(err, context.Canceled) || refreshes != 1 || state.EventSequence != 14 {
		t.Fatalf("state=%v refreshes=%d err=%v", state, refreshes, err)
	}
}
