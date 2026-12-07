package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/qiyuanhuakai/dezirclip/clients/go/client"
)

type historyActivation struct {
	window uintptr
	at     time.Time
}

func (observation *historyActivation) take(now time.Time) (*string, bool) {
	recorded := *observation
	*observation = historyActivation{}
	if recorded.at.IsZero() {
		return nil, true
	}
	age := now.Sub(recorded.at)
	if recorded.window == 0 || age < 0 || age > time.Second {
		return nil, false
	}
	expected := strconv.FormatUint(uint64(recorded.window), 10)
	return &expected, true
}

var historyPasteDiagnosticCount atomic.Uint32

var historyPasteDiagnosticsEnabled = func() bool {
	if os.Getenv("DZC_TEST_NATIVE_HISTORY_PASTE") != "1" || os.Getenv("GITHUB_ACTIONS") != "true" ||
		os.Getenv("RUNNER_ENVIRONMENT") != "github-hosted" {
		return false
	}
	profile := filepath.Clean(os.Getenv("DEZIRCLIP_DB_PATH"))
	return filepath.IsAbs(profile) && filepath.Base(profile) == "clipboard.db" &&
		strings.EqualFold(filepath.Dir(filepath.Dir(profile)), filepath.Clean(os.Getenv("RUNNER_TEMP")))
}()

func historyPasteDiagnostic(format string, args ...any) {
	if historyPasteDiagnosticsEnabled && historyPasteDiagnosticCount.Add(1) <= 24 {
		fmt.Fprintf(os.Stderr, "Native history paste fixture: "+format+"\n", args...)
	}
}

func historyPasteErrorCode(err error) string {
	if err == nil {
		return "none"
	}
	var remote *client.RemoteError
	if errors.As(err, &remote) {
		return string(remote.Code)
	}
	return fmt.Sprintf("%T", err)
}
