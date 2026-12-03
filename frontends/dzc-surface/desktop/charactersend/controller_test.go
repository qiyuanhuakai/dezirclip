package charactersend

import (
	"context"
	"errors"
	"testing"

	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
)

func TestCharacterSendFallsBackForDefinitivelyMissingTarget(t *testing.T) {
	var controller Controller
	original := Scope{ServiceInstanceId: "original", ExpectedEpoch: 8}
	request := controller.Begin(original, "text", "∑", false)
	var calls []protocol.WindowEmojiParams
	result := request.Apply(t.Context(), Effects{
		CanAutoPaste: func(context.Context) (bool, error) { return true, nil },
		Send: func(_ context.Context, params protocol.WindowEmojiParams) (string, error) {
			calls = append(calls, params)
			if params.Paste {
				return "target_required", nil
			}
			return "completed", nil
		},
	})
	if result != (Result{Outcome: Copied, TargetMissing: true}) || len(calls) != 2 ||
		!calls[0].Paste || calls[1].Paste || calls[1].ServiceInstanceId != original.ServiceInstanceId ||
		calls[1].ExpectedEpoch != original.ExpectedEpoch || calls[1].Content != "∑" {
		t.Fatalf("result %+v, requests %+v", result, calls)
	}
	if finished, current := controller.Finish(request, Scope{ServiceInstanceId: "replacement", ExpectedEpoch: 8}); !finished || current {
		t.Fatal("late reply could not be retired or was accepted by a replacement Host")
	}
}

func TestCharacterSendDoesNotReplayUnknownPaste(t *testing.T) {
	var controller Controller
	request := controller.Begin(Scope{ServiceInstanceId: "host"}, "text", "∑", false)
	failure := errors.New("paste acknowledgement lost")
	calls := 0
	result := request.Apply(t.Context(), Effects{
		CanAutoPaste: func(context.Context) (bool, error) { return true, nil },
		Send: func(_ context.Context, params protocol.WindowEmojiParams) (string, error) {
			if !params.Paste {
				t.Fatal("unknown paste was followed by a copy")
			}
			calls++
			return "", failure
		},
	})
	if calls != 1 || result.Outcome != Failed || !errors.Is(result.Err, failure) || result.TargetMissing {
		t.Fatalf("result %+v after %d sends", result, calls)
	}
}
