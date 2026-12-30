package client

import (
	"bufio"
	"context"
	"encoding/hex"
	"errors"
	"github.com/MoeForge/moego/json"
	"golang.org/x/sys/unix"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"time"
)

func desktopCLIProcessAttrs() *syscall.SysProcAttr { return nil }
func grantFocusRestore(net.Conn) error             { return nil }
func openControlFile(string) (*os.File, error)     { return nil, ErrProtocol }

func dialLocal(ctx context.Context, address string, expectedPID uint32) (net.Conn, error) {
	var d net.Dialer
	conn, err := d.DialContext(ctx, "unix", address)
	if err != nil {
		return nil, err
	}
	raw, err := conn.(*net.UnixConn).SyscallConn()
	valid := false
	if err == nil {
		err = raw.Control(func(fd uintptr) {
			cred, e := unix.GetsockoptXucred(int(fd), unix.SOL_LOCAL, unix.LOCAL_PEERCRED)
			pid, p := unix.GetsockoptInt(int(fd), unix.SOL_LOCAL, unix.LOCAL_PEERPID)
			valid = e == nil && cred.Uid == uint32(os.Geteuid()) && p == nil && pid > 0 && (expectedPID == 0 || uint32(pid) == expectedPID && signedPeer(int(fd)))
		})
	}
	if err != nil || !valid {
		conn.Close()
		return nil, ErrProtocol
	}
	return conn, nil
}

func bundledHelper() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	exe, err = filepath.EvalSymlinks(exe)
	contents := filepath.Dir(filepath.Dir(exe))
	if err != nil || filepath.Base(filepath.Dir(exe)) != "MacOS" || filepath.Base(contents) != "Contents" || filepath.Ext(filepath.Dir(contents)) != ".app" {
		return "", ErrProtocol
	}
	path := filepath.Join(contents, "Helpers", "dzc-darwin-host")
	if actual, err := filepath.EvalSymlinks(path); err != nil || actual != path {
		return "", ErrProtocol
	}
	return path, nil
}

var ErrProfileKeyUnavailable = errors.New("profile_key_unavailable")

// LaunchBundledDesktop holds the helper's lifetime pipe independently of every
// request stream. Closing the initial Client must not stop the helper.
func LaunchBundledDesktop(ctx context.Context, version, root string) (*Client, func(), error) {
	return launchBundledDesktop(ctx, version, root, false)
}

// AuthorizeBundledDesktop retries only after explicit user consent to a Keychain prompt.
func AuthorizeBundledDesktop(ctx context.Context, version, root string) (*Client, func(), error) {
	return launchBundledDesktop(ctx, version, root, true)
}

func launchBundledDesktop(ctx context.Context, version, root string, authorize bool) (*Client, func(), error) {
	helper, err := bundledHelper()
	if err != nil {
		return nil, nil, err
	}
	if !filepath.IsAbs(root) || version == "" {
		return nil, nil, ErrProtocol
	}
	if err = os.MkdirAll(root, 0700); err != nil {
		return nil, nil, err
	}
	root, err = filepath.EvalSymlinks(root)
	if err != nil {
		return nil, nil, err
	}
	args := []string{root}
	timeout := 30 * time.Second
	if authorize {
		args = []string{"--authorize-profile", root}
		timeout = 3 * time.Minute
	}
	cmd := exec.Command(helper, args...)
	cmd.Stderr = os.Stderr
	input, err := cmd.StdinPipe()
	if err != nil {
		return nil, nil, err
	}
	output, err := cmd.StdoutPipe()
	if err != nil {
		input.Close()
		return nil, nil, err
	}
	defer output.Close()
	if err = cmd.Start(); err != nil {
		input.Close()
		return nil, nil, err
	}
	stop := func() {
		input.Close()
		timer := time.AfterFunc(6*time.Second, func() { _ = cmd.Process.Kill() })
		defer timer.Stop()
		_ = cmd.Wait()
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	timedOut := context.AfterFunc(ctx, func() { _ = output.Close() })
	raw, err := bufio.NewReaderSize(output, 4096).ReadSlice('\n')
	timedOut()
	defer clear(raw)
	if err == nil && string(raw) == "profile_key_unavailable\n" {
		stop()
		return nil, nil, ErrProfileKeyUnavailable
	}
	var receipt struct{ Instance, Grant, Socket string }
	if err != nil || json.Unmarshal(raw, &receipt) != nil || len(receipt.Grant) != 64 || len(receipt.Instance) != 36 || filepath.Base(receipt.Socket) != "host.sock" {
		stop()
		return nil, nil, ErrProtocol
	}
	var token [32]byte
	if _, err = hex.Decode(token[:], []byte(receipt.Grant)); err != nil {
		stop()
		return nil, nil, ErrProtocol
	}
	clear(token[:])
	endpoint := desktopEndpoint{Database: filepath.Join(root, "profile", "history.sqlite3"), Address: receipt.Socket, PID: uint32(cmd.Process.Pid), Instance: receipt.Instance, Version: version, bundledGrant: receipt.Grant}
	client, err := endpoint.connect(ctx, version)
	if err != nil {
		stop()
		return nil, nil, err
	}
	return client, stop, nil
}

// Desktop tools never resolve a second installation or an executable on PATH.
func packageToolCommand(ctx context.Context, action string) (*exec.Cmd, error) {
	switch action {
	case "installed-apps", "running-paste-apps", "default-apps", "evaluate-update", "preview-theme":
		helper, err := bundledHelper()
		if err != nil {
			return nil, err
		}
		return exec.CommandContext(ctx, helper, "desktop-tools", action), nil
	default:
		return nil, ErrProtocol
	}
}
