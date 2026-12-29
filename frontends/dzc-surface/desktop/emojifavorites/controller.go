// Package emojifavorites manages the ordered favorites of one desktop session.
package emojifavorites

import (
	"context"
	"github.com/MoeForge/moego/json"
	"errors"
	"slices"
)

type Scope struct {
	Instance string
	Epoch    uint64
}

type Controller struct {
	scope                    Scope
	revision                 uint64
	paths                    []string
	ready, loading, changing bool
	failed                   bool
}

type Request struct {
	owner    *Controller
	scope    Scope
	revision uint64
}

type Change struct {
	request   Request
	preferred []string
	saved     string
}

type Port struct {
	List      func(context.Context, Scope) ([]string, error)
	Mutate    func(context.Context, Scope, string, string) (string, error)
	SaveOrder func(context.Context, Scope, string) error
}

func (c *Controller) Sync(scope Scope) bool {
	if c.scope == scope {
		return false
	}
	*c = Controller{scope: scope, revision: c.revision + 1}
	return true
}

func (c *Controller) Ready() bool               { return c.ready }
func (c *Controller) Loading() bool             { return c.loading }
func (c *Controller) Changing() bool            { return c.changing }
func (c *Controller) Failed() bool              { return c.failed }
func (c *Controller) Count() int                { return len(c.paths) }
func (c *Controller) Path(index int) string     { return c.paths[index] }
func (c *Controller) Contains(path string) bool { return slices.Contains(c.paths, path) }

func (c *Controller) ticket() Request {
	c.revision++
	return Request{owner: c, scope: c.scope, revision: c.revision}
}

func (c *Controller) accepts(request Request, current Scope) bool {
	return request.owner == c && request.scope == current && c.scope == current && request.revision == c.revision
}

func (c *Controller) BeginRead(scope Scope) (Request, bool) {
	c.Sync(scope)
	if scope.Instance == "" || c.loading || c.changing {
		return Request{}, false
	}
	c.loading, c.failed = true, false
	return c.ticket(), true
}

func (c *Controller) FinishRead(request Request, current Scope, paths []string, saved string, err error) bool {
	if !c.loading || !c.accepts(request, current) {
		return false
	}
	c.loading, c.ready, c.failed = false, err == nil, err != nil
	if err == nil {
		c.paths = Ordered(paths, decodeOrder(saved))
	}
	return true
}

func (c *Controller) UpdateOrder(saved string) {
	if c.ready {
		c.paths = Ordered(c.paths, decodeOrder(saved))
	}
}

func (c *Controller) BeginChange(scope Scope, saved string) (Change, bool) {
	c.Sync(scope)
	if scope.Instance == "" || c.changing {
		return Change{}, false
	}
	var preferred []string
	if c.ready {
		preferred = slices.Clone(c.paths)
	} else {
		preferred = decodeOrder(saved)
	}
	c.changing, c.loading = true, false
	return Change{request: c.ticket(), preferred: preferred, saved: saved}, true
}

func (c *Controller) FinishChange(change Change, current Scope, paths []string) bool {
	if !c.changing || !c.accepts(change.request, current) {
		return false
	}
	c.changing = false
	if paths != nil {
		c.ready, c.failed = true, false
		c.paths = slices.Clone(paths)
	}
	return true
}

func decodeOrder(saved string) []string {
	var preferred []string
	_ = json.Unmarshal([]byte(saved), &preferred)
	return preferred
}

func Ordered(paths, preferred []string) []string {
	remaining := make(map[string]bool, len(paths))
	for _, path := range paths {
		remaining[path] = true
	}
	order := make([]string, 0, len(paths))
	for _, sequence := range [][]string{preferred, paths} {
		for _, path := range sequence {
			if remaining[path] {
				order = append(order, path)
				delete(remaining, path)
			}
		}
	}
	return order
}

func (change Change) Run(ctx context.Context, port Port, action string, paths []string) ([]string, error) {
	scope := change.request.scope
	preferred := slices.Clone(change.preferred)
	var changeError error
	seen := make(map[string]bool, len(paths))
	for _, path := range paths {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if seen[path] {
			continue
		}
		seen[path] = true
		imported, err := port.Mutate(ctx, scope, action, path)
		if err != nil {
			changeError = errors.Join(changeError, err)
		} else if imported != "" {
			preferred = append(preferred, imported)
		}
	}
	current, err := port.List(ctx, scope)
	if err != nil {
		return nil, errors.Join(changeError, err)
	}
	order := Ordered(current, preferred)
	encoded, err := json.Marshal(order)
	if err == nil && string(encoded) != change.saved {
		err = port.SaveOrder(ctx, scope, string(encoded))
	}
	return order, errors.Join(changeError, err)
}
