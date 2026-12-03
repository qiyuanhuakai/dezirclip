package history

import "github.com/qiyuanhuakai/dezirclip/clients/go/protocol"

type ClearConfirmation struct {
	authority protocol.LibraryStateParams
}

func (h *Controller) RequestClear() bool {
	state := h.State()
	if h.Failed() || state.ServiceInstanceId == "" {
		return false
	}
	h.clearConfirmation = &ClearConfirmation{authority: protocol.LibraryStateParams{
		ServiceInstanceId: state.ServiceInstanceId,
		ExpectedEpoch:     state.PrivacyEpoch,
	}}
	return true
}

func (h *Controller) ClearConfirmation() *ClearConfirmation { return h.clearConfirmation }

func (h *Controller) CancelClear(request *ClearConfirmation) {
	if h.clearConfirmation == request {
		h.clearConfirmation = nil
	}
}

func (h *Controller) ConfirmClear(request *ClearConfirmation) (protocol.LibraryStateParams, bool) {
	if request == nil || h.clearConfirmation != request {
		return protocol.LibraryStateParams{}, false
	}
	h.clearConfirmation = nil
	return request.authority, h.ClearAuthorityCurrent(request.authority)
}

func (h *Controller) ClearAuthorityCurrent(authority protocol.LibraryStateParams) bool {
	state := h.State()
	return authority.ServiceInstanceId != "" && authority.ServiceInstanceId == state.ServiceInstanceId &&
		authority.ExpectedEpoch == state.PrivacyEpoch
}
