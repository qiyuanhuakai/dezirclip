package hosterrors

import (
	"context"
	"errors"
	"io"
	"net"
	"os"

	"github.com/qiyuanhuakai/dezirclip/clients/go/client"
)

// DiagnosticCategory classifies an error without exposing its message or request data.
func DiagnosticCategory(err error) string {
	if err == nil {
		return ""
	}
	var remote *client.RemoteError
	if errors.As(err, &remote) {
		switch string(remote.Code) {
		case "busy", "unavailable", "privacy_blocked", "privacy_epoch_changed", "permission_denied", "session_expired":
			return "remote-" + string(remote.Code)
		default:
			return "remote"
		}
	}
	if errors.Is(err, client.ErrProtocol) {
		return "protocol"
	}
	if errors.Is(err, context.Canceled) {
		return "cancelled"
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return "deadline"
	}
	if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
		return "eof"
	}
	var timeout net.Error
	if errors.As(err, &timeout) && timeout.Timeout() {
		return "transport-timeout"
	}
	if TransportFailure(err) {
		return "transport"
	}
	return "other"
}

// TransportFailure reports a local connection error that can warrant reconnecting.
// Callers decide whether the original operation can be safely repeated.
func TransportFailure(err error) bool {
	var remote *client.RemoteError
	if errors.As(err, &remote) || errors.Is(err, client.ErrProtocol) || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return false
	}
	var network *net.OpError
	return errors.As(err, &network) || errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) ||
		errors.Is(err, io.ErrClosedPipe) || errors.Is(err, net.ErrClosed) || errors.Is(err, os.ErrClosed) || nativeTransportFailure(err)
}
