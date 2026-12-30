package winv

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/qiyuanhuakai/dezirclip/clients/go/client"
	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
)

type System interface {
	BeginWinV(context.Context, bool) (protocol.WindowsSettingResult, error)
	FinishWinV(context.Context, string, bool) (bool, error)
	RestartExplorer(context.Context) error
}

type Change struct {
	scope                  Scope
	enabled, oldPreference bool
	oldKeys, newKeys       string
}

func (c *Change) Scope() Scope { return c.scope }

// WithBinding preserves unrelated shortcuts and existing spellings, including
// bindings saved by older desktop clients.
func WithBinding(raw string, enabled bool, matchesWinV func(string) bool) string {
	bindings := strings.FieldsFunc(raw, func(r rune) bool { return r == '\r' || r == '\n' })
	kept := bindings[:0]
	contains := false
	for _, binding := range bindings {
		if matchesWinV(binding) {
			contains = true
		} else {
			kept = append(kept, binding)
		}
	}
	if enabled == contains {
		return raw
	}
	if enabled {
		kept = append(kept, Binding)
	}
	return strings.Join(kept, "\n")
}

func (c *Change) Apply(ctx context.Context, system System,
	setHotkeys, setPreference func(context.Context, string) error) (err error) {
	receipt, err := system.BeginWinV(ctx, c.enabled)
	if err != nil {
		return err
	}
	if receipt.Token == "" {
		return client.ErrProtocol
	}
	var keysAttempted, restartAttempted, preferenceAttempted bool
	defer func() {
		if err == nil {
			return
		}
		cleanup, cancel := context.WithTimeout(context.Background(), 45*time.Second)
		defer cancel()
		// Release a newly claimed key before Explorer reacquires it.
		if c.enabled && keysAttempted {
			err = errors.Join(err, setHotkeys(cleanup, c.oldKeys))
		}
		_, rollbackErr := system.FinishWinV(cleanup, receipt.Token, true)
		err = errors.Join(err, rollbackErr)
		if restartAttempted && rollbackErr == nil {
			err = errors.Join(err, system.RestartExplorer(cleanup))
		}
		if !c.enabled && keysAttempted {
			err = errors.Join(err, setHotkeys(cleanup, c.oldKeys))
		}
		if preferenceAttempted {
			err = errors.Join(err, setPreference(cleanup, strconv.FormatBool(c.oldPreference)))
		}
	}()
	// Disabling must release Win+V before Windows restores its own shortcut.
	// A legacy takeover may have an effective claim that is absent from
	// oldKeys. Send the stored list unchanged to release that claim too.
	if !c.enabled && (c.oldPreference || c.newKeys != c.oldKeys) {
		keysAttempted = true
		if err := setHotkeys(ctx, c.newKeys); err != nil {
			return err
		}
	}
	if receipt.Value {
		restartAttempted = true
		if err := system.RestartExplorer(ctx); err != nil {
			return err
		}
	}
	if c.enabled {
		keysAttempted = true
		if err := setHotkeys(ctx, c.newKeys); err != nil {
			return err
		}
	}
	preferenceAttempted = true
	if err := setPreference(ctx, strconv.FormatBool(c.enabled)); err != nil {
		return err
	}
	_, err = system.FinishWinV(ctx, receipt.Token, false)
	return err
}
