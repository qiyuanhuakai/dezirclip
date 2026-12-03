package hosterrors

import (
	"testing"

	"golang.org/x/sys/windows"
)

func TestWindowsPipeDisconnectsAreTransportFailures(t *testing.T) {
	for _, failure := range []error{windows.ERROR_BROKEN_PIPE, windows.ERROR_NO_DATA, windows.ERROR_PIPE_NOT_CONNECTED} {
		if !TransportFailure(failure) {
			t.Fatalf("pipe disconnect was not recognized: %v", failure)
		}
	}
	for _, failure := range []error{windows.ERROR_ACCESS_DENIED, windows.ERROR_INVALID_DATA, windows.ERROR_OPERATION_ABORTED} {
		if TransportFailure(failure) {
			t.Fatalf("unrelated failure was replayed: %v", failure)
		}
	}
}
