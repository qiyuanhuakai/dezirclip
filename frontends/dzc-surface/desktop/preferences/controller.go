// Package preferences owns optimistic saves and snapshot refreshes for one
// settings presentation. Callers serialize access on their presentation thread.
package preferences

import "maps"

// Scope identifies the Host and authorization under which an operation began.
type Scope struct {
	Host  string
	Epoch uint64
}

type Write struct {
	key     string
	value   string
	scope   Scope
	retired bool
}

type Read struct {
	scope    Scope
	revision uint64
}

type Reset struct {
	scope Scope
}

type ReadResult uint8

const (
	IgnoreRead ReadResult = iota
	ApplyRead
	RetryRead
)

type Controller struct {
	writes            map[string]*Write
	read              *Read
	revision          uint64
	dirty             bool
	resetConfirmation *Reset
	resetting         *Reset
}

func (c *Controller) Pending(key string) bool {
	return c.writes[key] != nil
}

func (c *Controller) HasWrites() bool {
	return len(c.writes) != 0
}

func (c *Controller) Reading() bool {
	return c.read != nil
}

func (c *Controller) Retire(keepOptimisticValues bool) {
	c.read = nil
	c.dirty = false
	c.ResetApplied()
	if !keepOptimisticValues {
		c.writes = nil
		return
	}
	for _, write := range c.writes {
		write.retired = true
	}
}

func (c *Controller) RequestReset(scope Scope) {
	if scope.Host != "" && c.resetConfirmation == nil && c.resetting == nil && !c.HasWrites() {
		c.resetConfirmation = &Reset{scope: scope}
	}
}

func (c *Controller) ResetConfirmation() *Reset { return c.resetConfirmation }

func (c *Controller) CancelReset(reset *Reset) {
	if c.resetConfirmation == reset {
		c.resetConfirmation = nil
	}
}

func (c *Controller) ConfirmReset(reset *Reset, scope Scope, blocked bool) bool {
	if reset == nil || c.resetConfirmation != reset {
		return false
	}
	c.resetConfirmation = nil
	if blocked || reset.scope != scope || c.HasWrites() {
		return false
	}
	c.resetting = reset
	return true
}

// A successful acknowledgement still waits for the Host's settings-reset event.
func (c *Controller) ResetFailed(reset *Reset, scope Scope) bool {
	if reset == nil || c.resetting != reset {
		return false
	}
	c.resetting = nil
	return reset.scope == scope
}

func (c *Controller) ResetApplied() {
	c.resetConfirmation = nil
	c.resetting = nil
}

func (c *Controller) Displayed(saved map[string]string, key, fallback string) string {
	if write := c.writes[key]; write != nil {
		return write.value
	}
	if value, ok := saved[key]; ok {
		return value
	}
	return fallback
}

func (c *Controller) BeginWrite(scope Scope, key, value string) *Write {
	if scope.Host == "" || c.Pending(key) {
		return nil
	}
	if c.writes == nil {
		c.writes = make(map[string]*Write)
	}
	write := &Write{key: key, value: value, scope: scope}
	c.writes[key] = write
	return write
}

// FinishWrite retires a write without letting an old Host's result affect the
// current snapshot or its controls.
func (c *Controller) FinishWrite(write *Write, scope Scope) bool {
	if write == nil || write.retired || c.writes[write.key] != write {
		return false
	}
	delete(c.writes, write.key)
	if write.scope != scope {
		c.Invalidate()
		return false
	}
	return true
}

// Saved preserves the prior snapshot for consumers comparing visible changes.
func (c *Controller) Saved(saved map[string]string, key, value string) map[string]string {
	if previous, ok := saved[key]; ok && previous == value {
		return nil
	}
	next := maps.Clone(saved)
	if next == nil {
		next = make(map[string]string, 1)
	}
	next[key] = value
	c.revision++
	return next
}

func (c *Controller) Invalidate() {
	c.revision++
	c.dirty = true
}

func (c *Controller) BeginRead(scope Scope, blocked bool) *Read {
	if scope.Host == "" || !c.dirty || c.read != nil || c.HasWrites() || blocked {
		return nil
	}
	c.dirty = false
	c.read = &Read{scope: scope, revision: c.revision}
	return c.read
}

func (c *Controller) FinishRead(read *Read, scope Scope, blocked, succeeded bool) ReadResult {
	if read == nil || c.read != read {
		return IgnoreRead
	}
	c.read = nil
	if read.scope != scope || read.revision != c.revision || c.HasWrites() {
		c.dirty = true
		return RetryRead
	}
	if blocked || !succeeded {
		c.dirty = true
		return IgnoreRead
	}
	return ApplyRead
}
