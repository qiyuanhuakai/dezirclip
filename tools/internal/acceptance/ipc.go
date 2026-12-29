package acceptance

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// Readiness is an explicit response, not a startup delay. Timeouts close
// the pipe and stop the process tree, including on a failed client check.
func (s *suite) ready(cmd *exec.Cmd) (*child, string, error) {
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, "", err
	}
	cmd.Stderr = os.Stderr
	if err = cmd.Start(); err != nil {
		return nil, "", err
	}
	ready := make(chan string, 1)
	go func() {
		scanner := bufio.NewScanner(out)
		line := ""
		if scanner.Scan() {
			line = scanner.Text()
		}
		ready <- line
		_, _ = io.Copy(io.Discard, out)
	}()
	process := watch(cmd)
	select {
	case line := <-ready:
		if line != "" {
			return process, line, nil
		}
	case <-s.Done():
	case <-time.After(10 * time.Second):
	}
	process.stop()
	return nil, "", fmt.Errorf("%s did not signal readiness", filepath.Base(cmd.Path))
}
func protocolPeers(s *suite) error {
	p, e := scratch()
	if e != nil {
		return e
	}
	defer p.close()
	rust := s.example("ipc_protocol_fixture")
	client := filepath.Join(p.dir, suffix("protocol-fixture"))
	if e = s.unit("clients/go", "go", "build", "-mod=readonly", "-o", client, "./cmd/protocol-fixture"); e != nil {
		return e
	}
	for _, useGo := range []bool{true, false} {
		server, addr, err := s.ready(s.command(p.dir, p.env, rust, p.dir))
		if err != nil {
			return err
		}
		args := []string{client, strings.TrimSpace(addr)}
		if !useGo {
			args = []string{rust, "--identity-client", p.dir, strconv.Itoa(server.cmd.Process.Pid)}
		}
		if _, err = s.expect(p.dir, p.env, nil, args...); err == nil {
			err = server.wait(s, 10*time.Second)
		}
		server.stop()
		if err != nil {
			return err
		}
	}
	return nil
}

func captureLease(s *suite) error {
	p, e := scratch()
	if e != nil {
		return e
	}
	defer p.close()
	rust := s.example("ipc_protocol_fixture")
	variants := []string{"DISPLAY=:99", "DISPLAY=:99.0", "WAYLAND_DISPLAY=wayland-0",
		"WAYLAND_DISPLAY=" + filepath.Join(p.dir, "wayland-0"), "WAYLAND_DISPLAY=" + filepath.Join(p.dir, "alias")}
	cmd := s.command(p.dir, append(p.env, variants[0]), rust, "--capture-lease-fixture")
	stdin, e := cmd.StdinPipe()
	if e != nil {
		return e
	}
	defer stdin.Close()
	holder, ready, e := s.ready(cmd)
	if e != nil {
		return e
	}
	defer holder.stop()
	if ready != "capture-lease-acquired" {
		return errors.New("fixture did not acquire capture lease")
	}
	for _, held := range []bool{true, false} {
		for _, key := range variants {
			output, err := s.command(p.dir, append(p.env, key), rust, "--capture-lease-check").CombinedOutput()
			if held {
				var failed *exec.ExitError
				if !errors.As(err, &failed) || failed.ExitCode() != 3 || !bytes.Contains(output, []byte("capture-lease-busy")) {
					return errors.New("capture owner not respected across display aliases")
				}
			} else if err != nil || !bytes.Contains(output, []byte("capture-lease-acquired")) {
				return errors.New("stale lease after holder exit")
			}
		}
		if held {
			if _, e = io.WriteString(stdin, "\n"); e != nil {
				return e
			}
			if e = holder.wait(s, 6*time.Second); e != nil {
				return e
			}
		}
	}
	return nil
}
