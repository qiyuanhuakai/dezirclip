package history

import (
	"context"
	"errors"
	"testing"

	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
)

func actionFixture() (*Controller, EntryRef) {
	history := new(Controller)
	state := protocol.RuntimeState{ServiceInstanceId: "host", PrivacyEpoch: 12}
	history.Reset(state, Filter{})
	history.Apply(history.Request(), Page{State: state, Rows: []protocol.DesktopEntry{{Id: 8}}})
	return history, history.Reference(8, history.Generation())
}

func TestHistoryActionRejectsRetiredReferencesAndUndispatchedWork(t *testing.T) {
	history, ref := actionFixture()
	other, _ := actionFixture()
	if _, ready := other.BeginAction(ref, Delete, ActionOptions{}); ready {
		t.Fatal("other window accepted the reference")
	}
	request, ready := history.BeginAction(ref, Delete, ActionOptions{})
	if !ready {
		t.Fatal("current delete was not accepted")
	}
	history.Retire()
	if _, err := ExecuteAction(context.Background(), request, ActionPorts{}); !errors.Is(err, ErrActionSuperseded) {
		t.Fatalf("hidden presentation dispatched its queued delete: %v", err)
	}
	if _, ready := history.BeginAction(ref, Delete, ActionOptions{}); ready {
		t.Fatal("retired presentation accepted a stale reference")
	}
}

func TestHistoryActionCopyFallbackRequiresAnExplicitMissingTarget(t *testing.T) {
	for _, uncertain := range []bool{false, true} {
		history, ref := actionFixture()
		request, ready := history.BeginAction(ref, PasteFormatted, ActionOptions{DeleteAfterPaste: true})
		if !ready {
			t.Fatal("current paste was not accepted")
		}
		calls := 0
		ports := ActionPorts{
			CanAutoPaste: func(context.Context) (bool, error) { return true, nil },
			Copy: func(_ context.Context, params protocol.DesktopCopyParams) (string, error) {
				calls++
				if params.Id != 8 || params.ServiceInstanceId != "host" || params.ExpectedEpoch != 12 ||
					params.WithFormat == nil || !*params.WithFormat {
					t.Fatalf("paste lost the original entry or format: %+v", params)
				}
				if calls == 1 {
					if !params.Paste || params.DeleteAfterUse == nil || !*params.DeleteAfterUse {
						t.Fatal("original paste intent was lost")
					}
					if uncertain {
						return "", context.DeadlineExceeded
					}
					return "target_required", nil
				}
				if params.Paste || params.DeleteAfterUse != nil {
					t.Fatal("copy fallback retained a paste side effect")
				}
				return "completed", nil
			},
		}
		outcome, err := ExecuteAction(context.Background(), request, ports)
		if uncertain && (!errors.Is(err, context.DeadlineExceeded) || calls != 1) {
			t.Fatal("a paste with an unknown result was repeated")
		}
		if !uncertain && (err != nil || outcome != ActionCopied || calls != 2) {
			t.Fatal("explicit missing-target result did not copy successfully")
		}
		if _, err := ExecuteAction(context.Background(), request, ports); !errors.Is(err, ErrActionSuperseded) {
			t.Fatal("executed action was accepted twice")
		}
	}
}

func TestHistoryConfirmedDeleteRechecksTheOriginalGrant(t *testing.T) {
	history, ref := actionFixture()
	request, ready := history.BeginAction(ref, Delete, ActionOptions{ConfirmedDelete: true})
	if !ready {
		t.Fatal("confirmed delete was not accepted")
	}
	checked := false
	ports := ActionPorts{
		VerifyDeletion: func(_ context.Context, scope protocol.LibraryStateParams) error {
			checked = scope.ServiceInstanceId == "host" && scope.ExpectedEpoch == 12
			return ErrActionSuperseded
		},
		Mutate: func(context.Context, protocol.DesktopMutationParams) (int64, error) {
			t.Fatal("failed reauthorization reached the mutation")
			return 0, nil
		},
	}
	if _, err := ExecuteAction(context.Background(), request, ports); !errors.Is(err, ErrActionSuperseded) || !checked {
		t.Fatalf("changed authorization did not reject the original confirmation: %v", err)
	}
}

func TestWaylandDirectInsertionNeverReplaysThroughClipboard(t *testing.T) {
	for _, inputErr := range []error{nil, context.DeadlineExceeded} {
		model, ref := actionFixture()
		request, ready := model.BeginAction(ref, Paste, ActionOptions{Wayland: true})
		if !ready {
			t.Fatal("current paste unavailable")
		}
		outcome, err := ExecuteAction(context.Background(), request, ActionPorts{
			TryInsert: func(ctx context.Context, p protocol.DesktopCopyParams) (bool, error) {
				if p.Id != 8 || p.ServiceInstanceId != "host" || p.ExpectedEpoch != 12 {
					t.Fatal("selection changed")
				}
				return true, inputErr
			},
			Copy: func(context.Context, protocol.DesktopCopyParams) (string, error) {
				t.Fatal("clipboard changed after insertion")
				return "", nil
			},
		})
		if !errors.Is(err, inputErr) || err == nil && outcome != ActionPasted {
			t.Fatalf("unexpected result %v %v", outcome, err)
		}
	}
}
