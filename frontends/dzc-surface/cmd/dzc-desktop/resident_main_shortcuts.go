package main

import (
	"context"
	"log"
	"runtime"
	"slices"
	"time"

	"github.com/qiyuanhuakai/dezirclip/clients/go/client"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/winv"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/internal/desktop/application"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/internal/desktop/platform"
)

func matchesWinV(binding string) bool { return mainShortcutName(binding) == winv.Binding }

// Decide when the key arrives, not when a cold renderer finally consumes its
// pipe. A second press queued before the first frame must not hide that frame.
func mainShortcutIntent(visible bool) string {
	if !visible {
		return "show"
	}
	return "toggle"
}

// Older profiles can retain the takeover preference independently of the
// main shortcut list. Reconstruct the effective list only when Explorer
// still has Win+V disabled. Never change registry ownership on startup.
func restoredMainKeys(values map[string]string, systemDisabled func() (bool, error)) (string, error) {
	raw := values[mainShortcutSetting]
	if values[winv.Setting] != "true" {
		return raw, nil
	}
	withKey := winv.WithBinding(raw, true, matchesWinV)
	if withKey == raw {
		return raw, nil
	}
	disabled, err := systemDisabled()
	if err != nil || !disabled {
		return raw, err
	}
	return withKey, nil
}

func readMainShortcuts(parent context.Context, owner *client.Client) (map[string]string, error) {
	ctx, cancel := context.WithTimeout(parent, 2*time.Second)
	defer cancel()
	values, err := (&Library{owner}).reader().CurrentPreferenceValues(ctx)
	if err != nil {
		log.Print("Main window shortcut settings unavailable")
		return nil, err
	}
	if values == nil || runtime.GOOS != "windows" {
		return values, nil
	}
	// A failed Windows status read must not prevent other saved keys
	// from working, or release a previously acquired Win+V.
	values[mainShortcutSetting], err = restoredMainKeys(values, func() (bool, error) {
		return application.NewSystemSettings(owner).WinVStatus(ctx)
	})
	return values, err
}

// The UI thread owns all claims. The timer only reads saved settings and
// posts them back. A save, reset or shutdown invalidates even a queued read.
type residentMainShortcuts struct {
	registered    map[string]bool
	register      func(string) error
	unregister    func(string)
	read          func() (map[string]string, error)
	post          func(func())
	timer         *time.Timer
	generation    uint64
	recoveryShell func() (uintptr, time.Duration)
	recoveryBar   uintptr
	recoveryDelay time.Duration
	startRecovery func() (func(), error)
	stopRecovery  func()
}

func (s *residentMainShortcuts) endRecovery() {
	s.recoveryBar, s.recoveryDelay = 0, 0
	if s.stopRecovery != nil {
		s.stopRecovery()
		s.stopRecovery = nil
	}
}

func (s *residentMainShortcuts) release(key string) {
	if key == winv.Binding {
		s.endRecovery()
	}
	s.unregister(key)
}

// A binding alone, a successful hotkey test or an unowned Explorer
// setting does not grant permission to install the compatibility hook.
func (s *residentMainShortcuts) syncRecovery(optedIn bool) error {
	if !optedIn || !s.registered[winv.Binding] || s.startRecovery == nil {
		s.endRecovery()
		return nil
	}
	if s.recoveryShell != nil {
		bar, delay := s.recoveryShell()
		if s.recoveryBar != bar {
			// The replacement shell may install a handler ahead of the
			// original one. Retire the old registration only on replacement.
			s.endRecovery()
			s.recoveryBar = bar
		}
		if s.stopRecovery == nil {
			s.recoveryDelay = delay
			if delay > 0 {
				return nil
			}
		}
	}
	if s.stopRecovery == nil {
		stop, err := s.startRecovery()
		if err != nil {
			return err
		}
		s.stopRecovery = stop
	}
	return nil
}

func (s *residentMainShortcuts) cancel() {
	s.generation++
	if s.timer != nil {
		s.timer.Stop()
		s.timer = nil
	}
}

func (s *residentMainShortcuts) refresh() map[string]string {
	s.cancel()
	values, err := s.read()
	s.apply(values, err, 0)
	return values
}

// A DisabledHotkeys entry alone can belong to another program. Check the
// effective bindings and attempt to acquire a missing claim on explicit retry.
func (s *residentMainShortcuts) winVStatus(released bool) (bool, error) {
	if released && s.registered[winv.Binding] && s.startRecovery == nil {
		return true, nil
	}
	values := s.refresh()
	if values == nil {
		return false, client.ErrProtocol
	}
	if !released {
		// Consult the saved intent, not the renderer's potentially stale
		// copy during an upgrade or immediately after switching off.
		wanted := values[winv.Setting] == "true"
		if wanted && !s.registered[winv.Binding] {
			return true, winv.ErrSystemChanged
		}
		return wanted, nil
	}
	if s.recoveryDelay > 0 {
		return false, nil // The reply carries a bounded retry delay.
	}
	if values[winv.Setting] == "true" && s.startRecovery != nil && s.stopRecovery == nil {
		return true, winv.ErrClaim
	}
	if !s.registered[winv.Binding] && (values[winv.Setting] == "true" || slices.Contains(nativeMainChords(values[mainShortcutSetting]), winv.Binding)) {
		return true, winv.ErrClaim
	}
	return s.registered[winv.Binding], nil
}

func (s *residentMainShortcuts) apply(values map[string]string, readErr error, attempt int) {
	retry := values == nil || readErr != nil
	if values != nil {
		wanted := make(map[string]bool)
		for _, key := range mainHotkeyClaims(values[mainShortcutSetting], platform.NativeWayland()) {
			wanted[key] = true
		}
		if readErr != nil && s.registered[winv.Binding] {
			wanted[winv.Binding] = true
		}
		for key := range s.registered {
			if !wanted[key] {
				s.release(key)
				delete(s.registered, key)
			}
		}
		for key := range wanted {
			if s.registered[key] {
				continue
			}
			if err := s.register(key); err != nil {
				log.Printf("Main window shortcut unavailable: %v", err)
				retry = retry || key == winv.Binding
			} else {
				s.registered[key] = true
			}
		}
		if err := s.syncRecovery(values[winv.Setting] == "true"); err != nil {
			log.Printf("Win+V compatibility unavailable: %v", err)
			retry = true
		}
		retry = retry || s.recoveryDelay > 0
	}
	// Explorer and the outgoing instance may still own the chord at
	// startup. A hidden renderer cannot supply a focus event to retry it.
	if !retry || s.post == nil || attempt >= 6 {
		return
	}
	generation := s.generation
	s.timer = time.AfterFunc(max((150*time.Millisecond)<<attempt, s.recoveryDelay), func() {
		next, err := s.read()
		s.post(func() {
			if generation == s.generation {
				s.timer = nil
				s.apply(next, err, attempt+1)
			}
		})
	})
}
