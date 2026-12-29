package acceptance

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"time"
)

type child struct {
	cmd  *exec.Cmd
	done chan struct{}
	err  error
}

func (s *suite) start(dir string, env []string, args ...string) (*child, error) {
	cmd := s.command(dir, env, args...)
	cmd.Stderr = os.Stderr
	cmd.Stdout = os.Stderr
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	return watch(cmd), nil
}

func watch(cmd *exec.Cmd) *child {
	p := &child{cmd: cmd, done: make(chan struct{})}
	go func() { p.err = cmd.Wait(); close(p.done) }()
	return p
}

func (p *child) stop() {
	select {
	case <-p.done:
		return
	default:
	}
	_ = p.cmd.Cancel()
	<-p.done
}

func (p *child) wait(ctx context.Context, timeout time.Duration) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(timeout):
		return fmt.Errorf("%s did not exit within %s", p.cmd.Path, timeout)
	case <-p.done:
		return p.err
	}
}

func until(ctx context.Context, timeout time.Duration, what string, check func() bool) error {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	for ctx.Err() == nil {
		if check() {
			return nil
		}
		select {
		case <-ctx.Done():
		case <-time.After(40 * time.Millisecond):
		}
	}
	return fmt.Errorf("waiting for %s: %w", what, ctx.Err())
}
