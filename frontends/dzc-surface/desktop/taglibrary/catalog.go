// Package taglibrary owns the tag directory and the active tag query.
package taglibrary

import (
	"context"
	"iter"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
)

type Snapshot struct {
	counts map[string]uint64
	names  []string
}

func NewSnapshot(counts map[string]uint64) Snapshot {
	names := slices.Collect(maps.Keys(counts))
	slices.SortFunc(names, func(left, right string) int {
		if order := strings.Compare(strings.ToLower(left), strings.ToLower(right)); order != 0 {
			return order
		}
		return strings.Compare(left, right)
	})
	return Snapshot{counts: maps.Clone(counts), names: names}
}

func (s Snapshot) Len() int                 { return len(s.names) }
func (s Snapshot) Count(name string) uint64 { return s.counts[name] }
func (s Snapshot) Names() iter.Seq[string]  { return slices.Values(s.names) }

type Read struct {
	scope  protocol.LibraryStateParams
	cancel context.CancelFunc
}

func (r *Read) Scope() protocol.LibraryStateParams { return r.scope }

// Catalog is owned by one presentation. Transport runs separately and its
// result is applied by the same caller that started the read.
type Catalog struct {
	snapshot      Snapshot
	scope         protocol.LibraryStateParams
	read          *Read
	revision      uint64
	fresh, failed bool
}

func (c *Catalog) Snapshot() Snapshot { return c.snapshot }
func (c *Catalog) Revision() uint64   { return c.revision }
func (c *Catalog) Fresh() bool        { return c.fresh }
func (c *Catalog) Loading() bool      { return c.read != nil }
func (c *Catalog) Failed() bool       { return c.failed }

func (c *Catalog) Begin(session context.Context, state protocol.RuntimeState) (context.Context, *Read) {
	c.bind(scopeOf(state))
	if session == nil || session.Err() != nil || c.scope.ServiceInstanceId == "" || c.read != nil || c.fresh {
		return nil, nil
	}
	ctx, cancel := context.WithTimeout(session, 4*time.Second)
	c.read = &Read{scope: c.scope, cancel: cancel}
	c.failed = false
	return ctx, c.read
}

func (c *Catalog) Complete(read *Read, state protocol.RuntimeState, snapshot Snapshot, err error) bool {
	if read == nil || c.read != read {
		return false
	}
	if scope := scopeOf(state); read.scope != scope {
		c.bind(scope)
		return false
	}
	read.cancel()
	c.read = nil
	c.fresh, c.failed = err == nil, err != nil
	if c.fresh && !maps.Equal(c.snapshot.counts, snapshot.counts) {
		c.snapshot = snapshot
		c.revision++
	}
	return true
}

func (c *Catalog) Invalidate() {
	if c.read != nil {
		c.read.cancel()
		c.read = nil
	}
	c.fresh, c.failed = false, false
}

func (c *Catalog) Retire() {
	c.bind(protocol.LibraryStateParams{})
}

func (c *Catalog) bind(scope protocol.LibraryStateParams) {
	if c.scope == scope {
		return
	}
	c.Invalidate()
	c.snapshot = Snapshot{}
	c.scope = scope
	c.revision++
}

func scopeOf(state protocol.RuntimeState) protocol.LibraryStateParams {
	return protocol.LibraryStateParams{ServiceInstanceId: state.ServiceInstanceId, ExpectedEpoch: state.PrivacyEpoch}
}
