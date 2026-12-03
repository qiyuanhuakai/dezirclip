package pastemethod

import (
	"context"
	"errors"
	"reflect"
	"testing"
)

func TestRestartFailureRestoresOnlyStagedSettingOnOriginalHost(t *testing.T) {
	scope := Scope{ServiceInstanceId: "host", ExpectedEpoch: 4}
	for _, tc := range []struct {
		name, host, current string
		restore             bool
	}{
		{"unchanged staged value", "host", GameMode, true},
		{"different host", "new-host", GameMode, false},
		{"newer choice", "host", "shift_insert", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var sequence []string
			failure := errors.New("UAC cancelled")
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			changed, err := EnableGameMode(ctx, context.Background(), scope, "ctrl_v", Effects{
				IsAdmin: func(context.Context) (bool, error) { return false, nil },
				Confirm: func() (bool, error) {
					sequence = append(sequence, "confirm")
					return true, nil
				},
				Save: func(ctx context.Context, request Scope, value string) error {
					sequence = append(sequence, value)
					if ctx.Err() != nil || request.ServiceInstanceId != "host" {
						t.Fatalf("unexpected save scope: %v, %v", request, ctx.Err())
					}
					if value == GameMode && request.ExpectedEpoch != 4 || value == "ctrl_v" && request.ExpectedEpoch != 5 {
						t.Fatalf("unexpected epoch %v for %s", request, value)
					}
					return nil
				},
				Restart: func() error {
					sequence = append(sequence, "restart")
					cancel()
					return failure
				},
				ReadBack: func(ctx context.Context) (Scope, string, error) {
					sequence = append(sequence, "read")
					if ctx.Err() != nil {
						t.Fatal("recovery must survive retirement of the window")
					}
					return Scope{ServiceInstanceId: tc.host, ExpectedEpoch: 5}, tc.current, nil
				},
			})
			want := []string{"confirm", GameMode, "restart", "read"}
			if tc.restore {
				want = append(want, "ctrl_v")
			}
			if changed || !errors.Is(err, failure) || !reflect.DeepEqual(sequence, want) {
				t.Fatalf("changed=%v, error=%v, sequence=%v, want %v", changed, err, sequence, want)
			}
		})
	}
}

func TestCancelledWindowDoesNotStageAfterConfirmation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	changed, err := EnableGameMode(ctx, context.Background(), Scope{ServiceInstanceId: "host"}, "ctrl_v", Effects{
		IsAdmin: func(context.Context) (bool, error) { return false, nil },
		Confirm: func() (bool, error) {
			cancel()
			return true, nil
		},
		Save: func(context.Context, Scope, string) error {
			t.Fatal("retired confirmation must not write")
			return nil
		},
	})
	if changed || !errors.Is(err, context.Canceled) {
		t.Fatalf("changed=%v, error=%v", changed, err)
	}
}
