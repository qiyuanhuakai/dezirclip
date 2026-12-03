package backgroundfiles

import (
	"context"

	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
)

type Scope = protocol.LibraryStateParams

type Selection struct {
	scope Scope
}

type Status uint8

const (
	Cancelled Status = iota
	Saved
	TooLarge
	Failed
)

type Result struct {
	Status Status
	Path   string
}

type Controller struct {
	current *Selection
}

func (c *Controller) Busy() bool {
	return c.current != nil
}

func (c *Controller) Begin(scope Scope) *Selection {
	if c.Busy() || scope.ServiceInstanceId == "" {
		return nil
	}
	c.current = &Selection{scope: scope}
	return c.current
}

func (c *Controller) Finish(selection *Selection, scope Scope) bool {
	if selection == nil || c.current != selection {
		return false
	}
	c.current = nil
	return selection.scope == scope
}

func (c *Controller) Cancel() {
	c.current = nil
}

func (s *Selection) Apply(ctx context.Context, paths []string, pickerError error,
	maxBytes int64, fileSize func(string) (int64, error),
	save func(context.Context, Scope, string) error,
) Result {
	if ctx.Err() != nil {
		return Result{Status: Cancelled}
	}
	if pickerError != nil {
		return Result{Status: Failed}
	}
	if len(paths) == 0 || paths[0] == "" {
		return Result{Status: Cancelled}
	}
	path := paths[0]
	size, err := fileSize(path)
	if ctx.Err() != nil {
		return Result{Status: Cancelled}
	}
	if err != nil {
		return Result{Status: Failed}
	}
	if size > maxBytes {
		return Result{Status: TooLarge}
	}
	if err := save(ctx, s.scope, path); err != nil {
		return Result{Status: Failed}
	}
	return Result{Status: Saved, Path: path}
}
