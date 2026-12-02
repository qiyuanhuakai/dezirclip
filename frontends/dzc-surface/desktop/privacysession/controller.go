// Package privacysession binds a session change to the presentation that requested it.
package privacysession

import (
	"errors"

	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
)

type Request struct {
	params protocol.DesktopPrivacySetParams
}

func (r *Request) Params() protocol.DesktopPrivacySetParams { return r.params }

type Controller struct {
	pending *Request
}

func (c *Controller) Retire() { c.pending = nil }

func (c *Controller) Begin(state protocol.RuntimeState, active bool) *Request {
	if c.pending != nil || state.ServiceInstanceId == "" {
		return nil
	}
	c.pending = &Request{params: protocol.DesktopPrivacySetParams{
		ServiceInstanceId: state.ServiceInstanceId,
		ExpectedEpoch:     state.PrivacyEpoch,
		Active:            active,
	}}
	return c.pending
}

func (c *Controller) Finish(request *Request, current protocol.RuntimeState, receipt protocol.DesktopRuntimeValue, err error) (bool, error) {
	if request == nil || request != c.pending {
		return false, nil
	}
	c.Retire()
	params := request.params
	if current.ServiceInstanceId != params.ServiceInstanceId || current.PrivacyEpoch != params.ExpectedEpoch {
		return false, nil
	}
	if err == nil && (receipt.State.ServiceInstanceId != params.ServiceInstanceId ||
		receipt.State.PrivacyEpoch != receipt.Privacy.PrivacyEpoch || receipt.State.PrivacyEpoch < params.ExpectedEpoch ||
		receipt.Privacy.Active != params.Active) {
		err = errors.New("PrivacyEpochChanged")
	}
	return true, err
}
