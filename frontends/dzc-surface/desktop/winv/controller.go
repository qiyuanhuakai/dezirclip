package winv

import "github.com/qiyuanhuakai/dezirclip/clients/go/protocol"

const Setting = "app.use_win_v_shortcut"
const Binding = "Super+V"

type Scope = protocol.LibraryStateParams

type View struct {
	Enabled, Known, Loading, Failed bool
	Confirming, Changing            bool
}

type StatusRead struct {
	scope Scope
}

type Controller struct {
	scope        Scope
	status       View
	read         *StatusRead
	confirmation *Change
	change       *Change
}

func (c *Controller) bind(scope Scope) {
	if c.scope != scope {
		c.scope = scope
		c.status = View{}
		c.read, c.confirmation = nil, nil
	}
}

func (c *Controller) View(scope Scope) View {
	c.bind(scope)
	view := c.status
	view.Loading, view.Confirming, view.Changing = c.read != nil, c.confirmation != nil, c.Changing()
	return view
}

func (c *Controller) Changing() bool { return c.change != nil }

func (c *Controller) RetirePresentation() {
	c.status = View{}
	c.read, c.confirmation = nil, nil
}

func (c *Controller) BeginStatus(scope Scope) *StatusRead {
	c.bind(scope)
	if scope.ServiceInstanceId == "" || c.read != nil || c.change != nil {
		return nil
	}
	c.status.Failed = false
	c.read = &StatusRead{scope: scope}
	return c.read
}

func (c *Controller) FinishStatus(request *StatusRead, current Scope, enabled bool, err error) bool {
	c.bind(current)
	if request == nil || c.read != request || request.scope != current {
		return false
	}
	c.read = nil
	c.status.Enabled, c.status.Known, c.status.Failed = enabled, err == nil, err != nil
	return true
}

func (c *Controller) RequestChange(scope Scope, enabled bool, oldKeys string, oldPreference bool, matchesWinV func(string) bool) {
	c.bind(scope)
	if !c.status.Known || c.read != nil || c.confirmation != nil || c.change != nil || enabled == c.status.Enabled {
		return
	}
	c.confirmation = &Change{
		scope: scope, enabled: enabled,
		oldKeys: oldKeys, newKeys: withBinding(oldKeys, enabled, matchesWinV), oldPreference: oldPreference,
	}
}

func (c *Controller) CancelConfirmation() { c.confirmation = nil }

func (c *Controller) BeginChange(current Scope) *Change {
	c.bind(current)
	if c.change != nil {
		return nil
	}
	change := c.confirmation
	c.confirmation = nil
	c.change = change
	return change
}

// FinishChange retires the old status so the next view can read Explorer's current setting.
func (c *Controller) FinishChange(request *Change, current Scope) bool {
	c.bind(current)
	if request == nil || c.change != request {
		return false
	}
	c.change = nil
	c.status = View{}
	return request.scope == current
}
