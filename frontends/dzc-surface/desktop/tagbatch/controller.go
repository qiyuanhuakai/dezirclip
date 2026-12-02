// Package tagbatch owns selection and confirmation for a tag's history query.
package tagbatch

import (
	"maps"
	"slices"

	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
)

const MaxSelectionIDs = 10_000

// Scope identifies the history view from which an action was requested.
type Scope struct {
	Tag, Query, Instance        string
	Generation, Revision, Epoch uint64
}

// Controller is used by a single presentation owner. Its zero value is disabled.
type Controller struct {
	enabled    bool
	generation uint64
	all        bool
	ids        map[int64]struct{} // exclusions when all is true
	pending    *Confirmation
	dispatched bool
}

type Confirmation struct {
	scope Scope
	count uint64
	all   bool
	ids   []int64
}

func (c *Controller) Enabled() bool      { return c.enabled }
func (c *Controller) Generation() uint64 { return c.generation }
func (c *Controller) AllSelected() bool  { return c.all && len(c.ids) == 0 }
func (c *Controller) Includes(id int64) bool {
	_, listed := c.ids[id]
	return id > 0 && listed != c.all
}

func (c *Controller) SetEnabled(enabled bool, generation uint64) {
	*c = Controller{enabled: enabled, generation: generation}
}

// Sync advances the presentation after a query or authority change.
func (c *Controller) Sync(generation uint64) bool {
	if !c.enabled || c.generation == generation {
		return false
	}
	changed := c.all || len(c.ids) > 0
	c.Clear(generation)
	return changed
}

func (c *Controller) Clear(generation uint64) {
	c.all, c.ids, c.generation = false, nil, generation
}

// RemoveKnown preserves the selection across incremental deletion events.
func (c *Controller) RemoveKnown(previous, current uint64, removed map[int64]struct{}) {
	if !c.enabled || c.generation != previous || c.pending != nil {
		return
	}
	for id := range removed {
		delete(c.ids, id)
	}
	c.generation = current
}

func (c *Controller) Toggle(id int64) bool {
	if !c.enabled || id <= 0 || c.pending != nil {
		return false
	}
	if _, listed := c.ids[id]; listed {
		delete(c.ids, id)
		return true
	}
	if len(c.ids) >= MaxSelectionIDs {
		return false
	}
	if c.ids == nil {
		c.ids = make(map[int64]struct{})
	}
	c.ids[id] = struct{}{}
	return true
}

func (c *Controller) ToggleAll() {
	if c.enabled && c.pending == nil {
		c.all, c.ids = !c.AllSelected(), nil
	}
}

func (c *Controller) Count(total uint64) uint64 {
	listed := uint64(len(c.ids))
	if c.all {
		return total - min(total, listed)
	}
	return listed
}

func (c *Controller) Prepare(scope Scope, total uint64) *Confirmation {
	count := c.Count(total)
	if !c.enabled || c.pending != nil || c.generation != scope.Generation ||
		count == 0 || scope.Tag == "" || scope.Instance == "" {
		return nil
	}
	ids := make([]int64, 0, len(c.ids))
	ids = append(ids, slices.Sorted(maps.Keys(c.ids))...)
	c.pending = &Confirmation{scope: scope, count: count, all: c.all, ids: ids}
	return c.pending
}

func (p *Confirmation) Tag() string   { return p.scope.Tag }
func (p *Confirmation) Count() uint64 { return p.count }
func (p *Confirmation) All() bool     { return p.all }

// Dispatch claims a confirmation once and returns only its originally bound request.
func (c *Controller) Dispatch(p *Confirmation, current Scope) (protocol.LibraryTagBatchParams, bool) {
	if p == nil || c.pending != p || c.dispatched || c.generation != current.Generation || p.scope != current {
		return protocol.LibraryTagBatchParams{}, false
	}
	c.dispatched = true
	request := protocol.LibraryTagBatchParams{
		ServiceInstanceId: p.scope.Instance, ExpectedEpoch: p.scope.Epoch,
		Name: p.scope.Tag, Scope: "selected", Ids: slices.Clone(p.ids),
	}
	if p.all {
		query := p.scope.Query
		request.Scope, request.Query = "all", &query
	}
	return request, true
}

func (c *Controller) Cancel(p *Confirmation) {
	if c.pending == p && !c.dispatched {
		c.pending = nil
	}
}

func (c *Controller) Complete(p *Confirmation) bool {
	if c.pending != p || !c.dispatched {
		return false
	}
	c.pending, c.dispatched = nil, false
	c.Clear(c.generation)
	return true
}
