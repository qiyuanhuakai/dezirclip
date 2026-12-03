package pastemethod

import (
	"context"
	"errors"

	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
)

const GameMode = "game_mode"

type Scope = protocol.LibraryStateParams

type Effects struct {
	IsAdmin  func(context.Context) (bool, error)
	Confirm  func() (bool, error)
	Save     func(context.Context, Scope, string) error
	Restart  func() error
	ReadBack func(context.Context) (Scope, string, error)
}

// EnableGameMode keeps the staging write scoped to the initiating window. An
// accepted restart and its compensation can finish after that window hides.
func EnableGameMode(ctx, restartCtx context.Context, scope Scope, previous string, effects Effects) (bool, error) {
	admin, err := effects.IsAdmin(ctx)
	if err != nil {
		return false, err
	}
	if !admin {
		if err := ctx.Err(); err != nil {
			return false, err
		}
		confirmed, err := effects.Confirm()
		if !confirmed || err != nil {
			return false, err
		}
	}
	if err := ctx.Err(); err != nil {
		return false, err
	}
	if err := effects.Save(ctx, scope, GameMode); err != nil {
		return false, err
	}
	if admin {
		return true, nil
	}
	if err := effects.Restart(); err != nil {
		current, value, rollbackErr := effects.ReadBack(restartCtx)
		if rollbackErr == nil && current.ServiceInstanceId == scope.ServiceInstanceId && value == GameMode {
			rollbackErr = effects.Save(restartCtx, current, previous)
		}
		return false, errors.Join(err, rollbackErr)
	}
	return true, nil
}
