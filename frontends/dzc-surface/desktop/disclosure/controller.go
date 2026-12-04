// Package disclosure owns the lifetime and authority of revealed history rows.
package disclosure

import (
	"context"
	"time"

	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
)

type Key struct {
	ID, Timestamp int64
}

type Scope struct {
	Host              string
	Epoch, Generation uint64
}

func (s Scope) sameSession(other Scope) bool { return s.Host == other.Host && s.Epoch == other.Epoch }

type Request struct {
	key    Key
	scope  Scope
	life   context.Context
	cancel context.CancelFunc
}

func (r *Request) ReadContext() (context.Context, context.CancelFunc) {
	return context.WithTimeout(r.life, 4*time.Second)
}

func (r *Request) Parameters() protocol.DesktopEntryParams {
	return protocol.DesktopEntryParams{
		Id: r.key.ID, ServiceInstanceId: r.scope.Host, ExpectedEpoch: r.scope.Epoch, Reveal: true,
	}
}

func (r *Request) Matches(row protocol.DesktopEntry, host protocol.RuntimeState) bool {
	return r.life.Err() == nil && row.Id == r.key.ID && row.Timestamp == r.key.Timestamp &&
		host.ServiceInstanceId == r.scope.Host && host.PrivacyEpoch == r.scope.Epoch
}

type Outcome uint8

const (
	Ignored Outcome = iota
	Concealed
	Failed
	Revealed
)

type Batch struct {
	scope    Scope
	excluded map[Key]bool
}

type row[Body any] struct {
	request *Request
	scope   Scope
	body    Body
	ready   bool
}

// Controller runs on the presentation executor. Requests may be read by the
// adapter's workers, but only this controller can admit or retire their bodies.
type Controller[Body any] struct {
	rows  map[Key]row[Body]
	batch *Batch
}

func (c *Controller[Body]) Active(key Key, scope Scope) bool {
	value, ok := c.rows[key]
	return ok && value.scope == scope && value.request.life.Err() == nil
}

func (c *Controller[Body]) Lookup(key Key, scope Scope) (Body, context.Context, bool) {
	value, ok := c.rows[key]
	if ok && value.ready && c.Active(key, scope) {
		return value.body, value.request.life, true
	}
	var zero Body
	return zero, nil, false
}

func (c *Controller[Body]) Begin(parent context.Context, key Key, scope Scope, focused, manual bool) (*Request, Outcome) {
	if parent == nil || parent.Err() != nil || scope.Host == "" {
		return nil, Ignored
	}
	batch := c.BatchAt(scope)
	if c.Active(key, scope) {
		if !manual {
			return nil, Ignored
		}
		if batch != nil {
			batch.excluded[key] = true
		}
		c.Forget(key)
		return nil, Concealed
	}
	if !focused || (!manual && (batch == nil || batch.excluded[key])) {
		return nil, Ignored
	}
	if manual && batch != nil {
		delete(batch.excluded, key)
	}
	c.Forget(key)
	life, cancel := context.WithCancel(parent)
	request := &Request{key: key, scope: scope, life: life, cancel: cancel}
	if c.rows == nil {
		c.rows = make(map[Key]row[Body])
	}
	c.rows[key] = row[Body]{request: request, scope: scope}
	return request, Ignored
}

func (c *Controller[Body]) Complete(request *Request, current Scope, focused bool, body Body, matched bool) Outcome {
	value := c.rows[request.key]
	if value.request != request || value.ready {
		return Ignored
	}
	if !focused || current != request.scope || request.life.Err() != nil {
		c.Forget(request.key)
		return Concealed
	}
	if !matched {
		c.Forget(request.key)
		if batch := c.BatchAt(current); batch != nil {
			batch.excluded[request.key] = true
		}
		return Failed
	}
	value.body, value.ready = body, true
	c.rows[request.key] = value
	return Revealed
}

func (c *Controller[Body]) Forget(key Key) bool {
	value, ok := c.rows[key]
	if ok {
		value.request.cancel()
		delete(c.rows, key)
	}
	return ok
}

func (c *Controller[Body]) Clear() []Key {
	c.batch = nil
	return c.prune(func(Key) bool { return false })
}

func (c *Controller[Body]) Prune(visible map[Key]struct{}) []Key {
	return c.prune(func(key Key) bool { _, keep := visible[key]; return keep })
}

func (c *Controller[Body]) prune(keep func(Key) bool) []Key {
	var retired []Key
	for key := range c.rows {
		if !keep(key) {
			c.Forget(key)
			retired = append(retired, key)
		}
	}
	return retired
}

func (c *Controller[Body]) StartBatch(scope Scope) {
	c.batch = &Batch{scope: scope, excluded: make(map[Key]bool)}
}

func (c *Controller[Body]) HasRows() bool { return len(c.rows) != 0 }

func (c *Controller[Body]) HasBatch() bool { return c.batch != nil }

func (c *Controller[Body]) BatchAt(scope Scope) *Batch {
	if c.batch != nil && c.batch.scope == scope {
		return c.batch
	}
	return nil
}

// ContinueBatch is valid only for the caller's verified deletion-only update.
func (c *Controller[Body]) ContinueBatch(batch *Batch, current Scope, removed map[int64]struct{}) {
	if batch == nil || !batch.scope.sameSession(current) {
		return
	}
	excluded := make(map[Key]bool, len(batch.excluded))
	for key := range batch.excluded {
		if _, deleted := removed[key.ID]; !deleted {
			excluded[key] = true
		}
	}
	c.batch = &Batch{scope: current, excluded: excluded}
}

func (c *Controller[Body]) RetainAfterDeletion(previous, current Scope, removed map[int64]struct{}) []Key {
	c.ContinueBatch(c.BatchAt(previous), current, removed)
	return c.prune(func(key Key) bool {
		value := c.rows[key]
		if _, deleted := removed[key.ID]; deleted || !value.ready || value.scope != previous || !previous.sameSession(current) {
			return false
		}
		value.scope = current
		c.rows[key] = value
		return true
	})
}
