// Package preview owns preview reads and their lifetimes.
package preview

import (
	"context"
	"slices"
)

// Cache belongs to one presentation and its serial executor. Workers only use
// their Load context and return to that executor to finish a request.
type Cache[K comparable, V any] struct {
	values  map[K]V
	pending map[K]*Load[K]
	recent  []K
}

type Load[K comparable] struct {
	key    K
	ctx    context.Context
	cancel context.CancelFunc
}

func (l *Load[K]) Context() context.Context { return l.ctx }

func (c *Cache[K, V]) Lookup(key K) (V, bool) {
	value, ok := c.values[key]
	return value, ok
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
	active := load != nil && load.ctx.Err() == nil
	if !c.Discard(load) {
		return false
	}
	if active {
		if c.values == nil {
			c.values = make(map[K]V)
		}
		if _, present := c.values[load.key]; !present {
			if len(c.recent) == 96 {
				delete(c.values, c.recent[0])
				copy(c.recent, c.recent[1:])
				c.recent = c.recent[:95]
			}
			c.recent = append(c.recent, load.key)
		}
		c.values[load.key] = value
	}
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
		c.values, c.recent = nil, nil
		return
	}
	c.recent = slices.DeleteFunc(c.recent, func(key K) bool {
		if !match(key) {
			return false
		}
		delete(c.values, key)
		return true
	})
}
