package winv

import (
	"errors"

	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
)

const Setting = "app.use_win_v_shortcut"
const Binding = "Super+V"

// ErrClaim means the resident did not acquire the shortcut. No settings
// write was attempted. The caller can retry without repeating a mutation.
var ErrClaim = errors.New("WinVShortcutBusy")

// The app still has the user's opt-in, but Explorer's corresponding
// setting changed. Only another explicit confirmation may reapply it.
var ErrSystemChanged = errors.New("WinVSystemChanged")

type Scope = protocol.LibraryStateParams

type View struct {
	Enabled, Known, Loading, Failed bool
	Confirming, Changing            bool
	NeedsRepair                     bool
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
	// A rejected claim does not make the Explorer setting unknown. Allow
	// the user to release the takeover even if another app now owns the key.
	c.status.NeedsRepair = errors.Is(err, ErrSystemChanged)
	c.status.Enabled, c.status.Failed = enabled, err != nil
	c.status.Known = err == nil || errors.Is(err, ErrClaim) || c.status.NeedsRepair
	return true
}

func (c *Controller) RequestChange(scope Scope, enabled bool, oldKeys string, oldPreference bool, matchesWinV func(string) bool) {
	c.bind(scope)
	repair := enabled && c.status.NeedsRepair
	if !c.status.Known || c.read != nil || c.confirmation != nil || c.change != nil || (enabled == c.status.Enabled && !repair) {
		return
	}
	c.confirmation = &Change{
		scope: scope, enabled: enabled,
		oldKeys: oldKeys, newKeys: WithBinding(oldKeys, enabled, matchesWinV), oldPreference: oldPreference,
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
