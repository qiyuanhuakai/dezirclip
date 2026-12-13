package history

import (
	"context"
	"errors"
	"slices"
	"sync/atomic"
	"time"

	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
)

type RowAction uint8

const (
	Copy RowAction = iota + 1
	CopyFormatted
	Paste
	PasteFormatted
	CopyImageAsBase64
	Open
	Share
	TogglePin
	Delete
)

func (a RowAction) NeedsContent() bool { return a != TogglePin && a != Delete }

type EntryRef struct {
	owner      *Controller
	generation uint64
	instance   string
	epoch      uint64
	id         int64
}

func (r EntryRef) ID() int64 { return r.id }

// Reference binds the row identity to the generation in which the view first
// presented it. A retired menu cannot use the same id in another presentation.
func (h *Controller) Reference(id int64, generation uint64) EntryRef {
	state := h.State()
	if id == 0 || generation != h.Generation() || state.ServiceInstanceId == "" ||
		slices.IndexFunc(h.rows, func(row protocol.DesktopEntry) bool { return row.Id == id }) < 0 {
		return EntryRef{}
	}
	return EntryRef{owner: h, generation: generation, instance: state.ServiceInstanceId, epoch: state.PrivacyEpoch, id: id}
}

func (h *Controller) IsCurrent(ref EntryRef) bool {
	state := h.State()
	return ref.owner == h && h.Generation() == ref.generation && ref.instance == state.ServiceInstanceId && ref.epoch == state.PrivacyEpoch
}

type ActionOptions struct {
	Reveal, Wayland, DeleteAfterPaste, ConfirmedDelete bool
}

type ActionRequest struct {
	entry      EntryRef
	action     RowAction
	options    ActionOptions
	desiredPin bool
	dispatched *atomic.Bool
}

func (h *Controller) BeginAction(ref EntryRef, action RowAction, options ActionOptions) (ActionRequest, bool) {
	if !h.IsCurrent(ref) || h.Failed() || h.action != nil || action < Copy || action > Delete ||
		options.ConfirmedDelete && action != Delete {
		return ActionRequest{}, false
	}
	index := slices.IndexFunc(h.rows, func(row protocol.DesktopEntry) bool { return row.Id == ref.id })
	if index < 0 {
		return ActionRequest{}, false
	}
	h.action = &atomic.Bool{}
	return ActionRequest{entry: ref, action: action, options: options, desiredPin: !h.rows[index].IsPinned, dispatched: h.action}, true
}

func (h *Controller) invalidateAction() {
	if h.action != nil {
		h.action.Store(true)
	}
}

func (h *Controller) EndAction(request ActionRequest) bool {
	if request.dispatched == nil || h.action != request.dispatched {
		return false
	}
	request.dispatched.Store(true)
	h.action = nil
	return true
}

// ActionPorts expose the existing Host operations and paste target. Each
// function is called at most once except when the Host explicitly confirms
// that no paste was dispatched and the operation can proceed as a copy.
type ActionPorts struct {
	Copy           func(context.Context, protocol.DesktopCopyParams) (string, error)
	CanAutoPaste   func(context.Context) (bool, error)
	TryInsert      func(context.Context, protocol.DesktopCopyParams) (bool, error)
	PasteCurrent   func(context.Context, protocol.LibraryStateParams) (bool, error)
	Open           func(context.Context, protocol.ExternalOpenParams) error
	Share          func(context.Context, protocol.ShareEntryParams) (bool, error)
	Mutate         func(context.Context, protocol.DesktopMutationParams) (int64, error)
	VerifyDeletion func(context.Context, protocol.LibraryStateParams) error
}

type ActionOutcome uint8

const (
	ActionCompleted ActionOutcome = iota
	ActionCopied
	ActionPasted
)

var ErrActionSuperseded = errors.New("history action is no longer current")

func ExecuteAction(session context.Context, request ActionRequest, ports ActionPorts) (ActionOutcome, error) {
	if request.dispatched == nil || !request.dispatched.CompareAndSwap(false, true) || session.Err() != nil {
		return ActionCompleted, ErrActionSuperseded
	}
	timeout := 4 * time.Second
	switch request.action {
	case Open:
		timeout = 15 * time.Second
	case Share:
		timeout = 16 * time.Second
	}
	ctx, cancel := context.WithTimeout(session, timeout)
	defer cancel()
	ref, options := request.entry, request.options
	scope := protocol.LibraryStateParams{ServiceInstanceId: ref.instance, ExpectedEpoch: ref.epoch}
	switch request.action {
	case Open:
		return ActionCompleted, ports.Open(ctx, protocol.ExternalOpenParams{
			Id: ref.id, ServiceInstanceId: ref.instance, ExpectedEpoch: ref.epoch, Reveal: options.Reveal,
		})
	case Share:
		_, err := ports.Share(ctx, protocol.ShareEntryParams{
			Id: ref.id, ServiceInstanceId: ref.instance, ExpectedEpoch: ref.epoch, Reveal: options.Reveal,
		})
		return ActionCompleted, err
	case TogglePin, Delete:
		mutation := protocol.DesktopMutationParams{Id: ref.id, ServiceInstanceId: ref.instance, ExpectedEpoch: ref.epoch, Action: "delete"}
		if request.action == TogglePin {
			mutation.Action, mutation.Pinned = "pin", &request.desiredPin
		}
		if options.ConfirmedDelete {
			if ports.VerifyDeletion == nil {
				return ActionCompleted, ErrActionSuperseded
			}
			if err := ports.VerifyDeletion(ctx, scope); err != nil {
				return ActionCompleted, err
			}
		}
		if err := ctx.Err(); err != nil {
			return ActionCompleted, err
		}
		_, err := ports.Mutate(ctx, mutation)
		return ActionCompleted, err
	default:
		return copyOrPaste(ctx, request, ports)
	}
}

func copyOrPaste(ctx context.Context, request ActionRequest, ports ActionPorts) (ActionOutcome, error) {
	ref, options := request.entry, request.options
	params := protocol.DesktopCopyParams{Id: ref.id, ServiceInstanceId: ref.instance, ExpectedEpoch: ref.epoch, Reveal: options.Reveal}
	wantsPaste := request.action == Paste || request.action == PasteFormatted
	if wantsPaste && !options.Wayland {
		paste, err := ports.CanAutoPaste(ctx)
		if err != nil {
			return ActionCompleted, err
		}
		params.Paste = paste
	}
	enabled := true
	if request.action == PasteFormatted || request.action == CopyFormatted {
		params.WithFormat = &enabled
	}
	if request.action == CopyImageAsBase64 {
		params.ImageAsBase64 = &enabled
	}
	if params.Paste {
		params.DeleteAfterUse = &options.DeleteAfterPaste
	}
	if wantsPaste && options.Wayland && ports.TryInsert != nil {
		inserted, err := ports.TryInsert(ctx, params)
		if err != nil {
			return ActionCompleted, err
		}
		if inserted {
			return ActionPasted, nil
		}
	}
	outcome, err := ports.Copy(ctx, params)
	if err == nil && outcome == "target_required" && params.Paste && ctx.Err() == nil {
		// The Host returned this before dispatch, leaving the action available as a copy.
		params.Paste, params.DeleteAfterUse = false, nil
		outcome, err = ports.Copy(ctx, params)
	}
	if err != nil {
		return ActionCompleted, err
	}
	if outcome != "completed" {
		return ActionCompleted, errors.New("unexpected clipboard action outcome")
	}
	if params.Paste {
		return ActionPasted, nil
	}
	if wantsPaste && options.Wayland {
		pasted, err := ports.PasteCurrent(ctx, protocol.LibraryStateParams{ServiceInstanceId: ref.instance, ExpectedEpoch: ref.epoch})
		if err != nil {
			return ActionCompleted, err
		}
		if pasted {
			return ActionPasted, nil
		}
	}
	return ActionCopied, nil
}
