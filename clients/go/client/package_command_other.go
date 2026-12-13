//go:build !darwin

package client

import (
	"context"
	"os/exec"
)

func packageToolCommand(ctx context.Context, action string) (*exec.Cmd, error) {
	return bundledCLI(ctx, "desktop-tools", action)
}
