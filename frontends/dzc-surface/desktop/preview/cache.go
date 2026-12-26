// Package preview owns preview reads and their lifetimes.
package preview

import (
	"context"
	"slices"
)

// Cache belongs to one presentation and its serial executor. Workers only use
// their Load context and return to that executor to finish a request.
type Cache[K comparable, V any] struct {
	values  map[K]cached[V]
	bytes   int
	pending map[K]*Load[K]
	recent  []K
}

type cached[V any] struct {
	value V
	bytes int
}

type Load[K comparable] struct {
	key    K
	ctx    context.Context
	cancel context.CancelFunc
}

func (l *Load[K]) Context() context.Context { return l.ctx }

func (c *Cache[K, V]) Lookup(key K) (V, bool) {
	value, ok := c.values[key]
	if ok {
		c.touch(key)
	}
	return value.value, ok
}

// Avoid reloading a visible entry just because the user scrolled back.
func (c *Cache[K, V]) touch(key K) {
	if i := slices.Index(c.recent, key); i >= 0 {
		copy(c.recent[i:], c.recent[i+1:])
		c.recent[len(c.recent)-1] = key
	} else {
		c.recent = append(c.recent, key)
	}
}

func (c *Cache[K, V]) Pending(key K) bool {
	l := c.pending[key]
	return l != nil && l.ctx.Err() == nil
}

func (c *Cache[K, V]) Begin(parent context.Context, key K) *Load[K] {
	if parent.Err() != nil || len(c.pending) >= 3 || c.pending[key] != nil {
		return nil
	}
	ctx, cancel := context.WithCancel(parent)
	load := &Load[K]{key: key, ctx: ctx, cancel: cancel}
	if c.pending == nil {
		c.pending = make(map[K]*Load[K])
	}
	c.pending[key] = load
	return load
}

// Complete reports whether it freed a reading slot. A cancelled result does
// not enter the cache but still frees a slot so the visible views can proceed.
func (c *Cache[K, V]) Complete(load *Load[K], value V) bool {
	return c.CompleteSized(load, value, 0, int(^uint(0)>>1))
}

// CompleteSized additionally enforces a decoded byte budget. Results too
// large for an empty cache never evict unrelated entries.
func (c *Cache[K, V]) CompleteSized(load *Load[K], value V, cost, budget int) bool {
	active := load != nil && load.ctx.Err() == nil
	if !c.Discard(load) {
		return false
	}
	if !active || cost < 0 || cost > budget {
		return true
	}
	if c.values == nil {
		c.values = make(map[K]cached[V])
	}
	c.bytes -= c.values[load.key].bytes
	c.touch(load.key)
	for len(c.recent) > 96 || c.bytes > budget-cost {
		oldest := c.recent[0]
		c.bytes -= c.values[oldest].bytes
		delete(c.values, oldest)
		c.recent = slices.Delete(c.recent, 0, 1)
	}
	c.values[load.key] = cached[V]{value: value, bytes: cost}
	c.bytes += cost
	return true
}

func (c *Cache[K, V]) Discard(load *Load[K]) bool {
	if load == nil || c.pending[load.key] != load {
		return false
	}
	delete(c.pending, load.key)
	load.cancel()
	return true
}

// Invalidate retires matching values and requests. A nil predicate matches
// every key. Cancelled workers keep their slots until they return.
func (c *Cache[K, V]) Invalidate(match func(K) bool) {
	for key, read := range c.pending {
		if match == nil || match(key) {
			read.cancel()
		}
	}
	if match == nil {
		c.values, c.recent, c.bytes = nil, nil, 0
		return
	}
	c.recent = slices.DeleteFunc(c.recent, func(key K) bool {
		if !match(key) {
			return false
		}
		c.bytes -= c.values[key].bytes
		delete(c.values, key)
		return true
	})
}
