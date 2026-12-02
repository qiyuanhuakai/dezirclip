// Package privacyfeedback owns the decision and a one-use feedback confirmation.
package privacyfeedback

import "github.com/qiyuanhuakai/dezirclip/clients/go/protocol"

type Confirmation struct {
	id       int64
	instance string
	epoch    uint64
	action   string
	loading  bool
	failed   bool
	report   protocol.DesktopPolicyDecision
}

func New(state protocol.RuntimeState, id int64, action string) *Confirmation {
	if state.ServiceInstanceId == "" || id == 0 || action == "" {
		return nil
	}
	return &Confirmation{id: id, instance: state.ServiceInstanceId, epoch: state.PrivacyEpoch, action: action, loading: true}
}

func (c *Confirmation) DecisionRequest() protocol.DesktopPolicyParams {
	id := c.id
	return protocol.DesktopPolicyParams{ServiceInstanceId: c.instance, ExpectedEpoch: c.epoch, Id: &id}
}

func (c *Confirmation) owns(state protocol.RuntimeState) bool {
	return state.ServiceInstanceId == c.instance && state.PrivacyEpoch == c.epoch
}

func (c *Confirmation) FinishDecision(state protocol.RuntimeState, decision protocol.DesktopPolicyDecision, err error) bool {
	if !c.loading || !c.owns(state) {
		return false
	}
	c.loading = false
	c.failed = err != nil || decision.FeedbackToken == nil || *decision.FeedbackToken == ""
	if !c.failed {
		c.report = decision
	}
	return true
}

func (c *Confirmation) Loading() bool { return c.loading }
func (c *Confirmation) Failed() bool  { return c.failed }

func (c *Confirmation) Decision() protocol.DesktopPolicyDecision { return c.report }

func (c *Confirmation) Confirm(state protocol.RuntimeState) (protocol.DesktopPolicyParams, bool) {
	if !c.owns(state) || c.report.FeedbackToken == nil {
		return protocol.DesktopPolicyParams{}, false
	}
	params := c.DecisionRequest()
	action, token := c.action, *c.report.FeedbackToken
	params.Action, params.FeedbackToken = &action, &token
	c.report = protocol.DesktopPolicyDecision{}
	return params, true
}

func (c *Confirmation) AffectedBy(event protocol.Event) bool {
	return event.Event == protocol.EventKindHistoryReset ||
		((event.Event == protocol.EventKindEntryUpdated || event.Event == protocol.EventKindEntryDeleted) &&
			event.Data.EntryId != nil && *event.Data.EntryId == c.id)
}
