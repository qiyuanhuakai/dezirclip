package clipboardimport

import "github.com/qiyuanhuakai/dezirclip/clients/go/protocol"

type Request struct {
	host  string
	epoch uint64
}

type Result uint8

const (
	Ignored Result = iota
	Saved
	Empty
	Protected
	Failed
)

type Controller struct {
	active *Request
}

func (c *Controller) Pending() bool { return c.active != nil }

func (c *Controller) Retire() { c.active = nil }

func (c *Controller) Begin(state protocol.RuntimeState, available bool) *Request {
	if !available || state.ServiceInstanceId == "" || c.Pending() {
		return nil
	}
	c.active = &Request{host: state.ServiceInstanceId, epoch: state.PrivacyEpoch}
	return c.active
}

func (c *Controller) Current(request *Request, state protocol.RuntimeState, available bool) bool {
	return available && request != nil && c.active == request &&
		request.host == state.ServiceInstanceId && request.epoch == state.PrivacyEpoch
}

func (c *Controller) Finish(request *Request, state protocol.RuntimeState, available, stored bool, err error) Result {
	if request == nil || c.active != request {
		return Ignored
	}
	current := c.Current(request, state, available)
	c.active = nil
	switch {
	case !current:
		return Ignored
	case err != nil && err.Error() == "SensitiveAccessDenied":
		return Protected
	case err != nil:
		return Failed
	case stored:
		return Saved
	default:
		return Empty
	}
}
