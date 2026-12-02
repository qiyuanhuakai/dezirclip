// Package privacyrules owns the rule list and its inline removal confirmation.
package privacyrules

import (
	"slices"

	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
)

type Scope struct {
	Instance string
	Epoch    uint64
}

type Request struct {
	owner    *Controller
	scope    Scope
	revision uint64
	rule     string
}

func (r Request) Params() protocol.DesktopPolicyParams {
	params := protocol.DesktopPolicyParams{ServiceInstanceId: r.scope.Instance, ExpectedEpoch: r.scope.Epoch}
	if r.rule != "" {
		rule := r.rule
		params.RuleId = &rule
	}
	return params
}

type View struct {
	Started, Loading, Failed bool
	Rules                    []protocol.PolicyRuleValue
	Confirmation             string
	Removing, ActionFailed   bool
}

type Controller struct {
	scope    Scope
	revision uint64
	view     View
}

func (c *Controller) View() View { return c.view }

func (c *Controller) Retire() {
	c.revision++
	c.view = View{}
}

func (c *Controller) Sync(scope Scope) {
	if c.scope != scope {
		c.Retire()
		c.scope = scope
	}
}

func (c *Controller) ticket(rule string) Request {
	c.revision++
	return Request{owner: c, scope: c.scope, revision: c.revision, rule: rule}
}

func (c *Controller) accepts(request Request, scope Scope) bool {
	return request.owner == c && request.scope == c.scope && request.scope == scope && request.revision == c.revision
}

func (c *Controller) BeginRead(scope Scope) (Request, bool) {
	c.Sync(scope)
	if scope.Instance == "" || c.view.Loading || c.view.Removing {
		return Request{}, false
	}
	c.view = View{Started: true, Loading: true}
	return c.ticket(""), true
}

func (c *Controller) FinishRead(read Request, scope Scope, rules []protocol.PolicyRuleValue, err error) bool {
	if !c.view.Loading || !c.accepts(read, scope) {
		return false
	}
	c.view = View{Started: true, Failed: err != nil}
	if err == nil {
		c.view.Rules = slices.Clone(rules)
	}
	return true
}

func (c *Controller) Confirm(scope Scope, id string) bool {
	if c.scope != scope || c.view.Removing ||
		(id != "" && !slices.ContainsFunc(c.view.Rules, func(rule protocol.PolicyRuleValue) bool { return rule.Id == id })) {
		return false
	}
	c.view.Confirmation, c.view.ActionFailed = id, false
	return true
}

func (c *Controller) BeginRemoval(scope Scope, id string) (Request, bool) {
	if c.scope != scope || id == "" || c.view.Confirmation != id || c.view.Removing {
		return Request{}, false
	}
	c.view.Removing, c.view.ActionFailed = true, false
	return c.ticket(id), true
}

func (c *Controller) FinishRemoval(change Request, scope Scope, err error) bool {
	if !c.view.Removing || !c.accepts(change, scope) {
		return false
	}
	if err == nil {
		c.Retire()
	} else {
		c.view.Removing, c.view.ActionFailed = false, true
	}
	return true
}
