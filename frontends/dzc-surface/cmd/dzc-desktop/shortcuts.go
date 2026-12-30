package main

import (
	"context"
	"errors"
	"log"
	"slices"
	"strings"
	"time"

	"github.com/qiyuanhuakai/dezirclip/clients/go/client"
	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/shortcutsettings"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/winv"
)

const mainShortcutSetting = shortcutsettings.MainKey
const maxMainHotkeyBytes = 2064

func (s *DesktopShell) SetMainHotkeys(ctx context.Context, hotkeys string, epoch uint64) error {
	return s.setMainHotkeysOwned(ctx, hotkeys, protocol.LibraryStateParams{ExpectedEpoch: epoch})
}

func (s *DesktopShell) setMainHotkeysOwned(ctx context.Context, hotkeys string, scope protocol.LibraryStateParams) error {
	request := residentRequest{
		Operation: "main-hotkeys", Hotkey: hotkeys, Instance: scope.ServiceInstanceId, Epoch: scope.ExpectedEpoch,
	}
	// Explorer's window may be back before its previous hotkey is released.
	// Stay on the confirmation worker and retry only a known pre-write failure.
	for attempt := 0; ; attempt++ {
		err := s.resident.send(ctx, request, 10*time.Second)
		if !errors.Is(err, winv.ErrClaim) || scope.ServiceInstanceId == "" || attempt >= 5 {
			return err
		}
		timer := time.NewTimer((100 * time.Millisecond) << attempt)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}
	}
}

func (s *DesktopShell) ResetSettings(ctx context.Context, epoch uint64) error {
	err := s.resident.send(ctx, residentRequest{Operation: "reset-settings", Epoch: epoch}, 15*time.Second)
	if err != nil {
		log.Printf("Settings reset request failed: %v", err)
	}
	return err
}

func resetSettings(owner *client.Client, epoch uint64) error {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	var result protocol.OperationResult
	err := owner.DesktopCall(ctx, protocol.MethodDesktopSettingsReset, protocol.LibraryStateParams{
		ServiceInstanceId: owner.Hello().State.ServiceInstanceId, ExpectedEpoch: epoch,
	}, "OperationResult", &result)
	if err == nil && !result.Performed {
		return client.ErrProtocol
	}
	return err
}

func (s *DesktopShell) SetSearchHotkey(ctx context.Context, hotkey string, epoch uint64) error {
	return s.resident.send(ctx, residentRequest{Operation: "search-hotkey", Hotkey: hotkey, Epoch: epoch}, 10*time.Second)
}

func (s *DesktopShell) SetPasteHotkey(ctx context.Context, key, hotkey string, epoch uint64) error {
	return s.resident.send(ctx, residentRequest{Operation: "paste-hotkey", Panel: key, Hotkey: hotkey, Epoch: epoch}, 10*time.Second)
}

func persistActionHotkey(owner *client.Client, key, hotkey string, epoch uint64) error {
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	var result protocol.OperationResult
	err := owner.DesktopCall(ctx, protocol.MethodDesktopHotkeyActionSet, protocol.ActionHotkeyParams{
		ServiceInstanceId: owner.Hello().State.ServiceInstanceId, ExpectedEpoch: epoch, Key: key, Hotkey: hotkey,
	}, "OperationResult", &result)
	if err == nil && !result.Performed {
		return client.ErrProtocol
	}
	return err
}

func (s *DesktopShell) SetPanelHotkey(ctx context.Context, key, hotkey string, epoch uint64) error {
	return s.resident.send(ctx, residentRequest{Operation: "panel-hotkey", Panel: key, Hotkey: hotkey, Epoch: epoch}, 15*time.Second)
}

func persistPanelHotkey(owner *client.Client, key, hotkey string, epoch uint64) error {
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	var result protocol.OperationResult
	err := owner.DesktopCall(ctx, protocol.MethodDesktopHotkeyPanelSet, protocol.PanelHotkeyParams{
		ServiceInstanceId: owner.Hello().State.ServiceInstanceId, ExpectedEpoch: epoch, Key: key, Hotkey: hotkey,
	}, "OperationResult", &result)
	if err == nil && !result.Performed {
		return client.ErrProtocol
	}
	return err
}

func nativeMainChords(raw string) []string {
	parts := strings.FieldsFunc(raw, func(r rune) bool { return r == '\r' || r == '\n' })
	for i, part := range parts {
		parts[i] = mainShortcutName(part)
	}
	return slices.DeleteFunc(parts, func(chord string) bool { return chord == "" })
}

// Preserve unsupported mouse bindings in storage when switching desktops.
func mainHotkeyClaims(raw string, keyboardOnly bool) []string {
	bindings := nativeMainChords(raw)
	if !keyboardOnly {
		return bindings
	}
	return slices.DeleteFunc(bindings, func(chord string) bool { return chord == "MouseMiddle" })
}

// Release every successful keyboard claim before another instance can
// start. The outgoing AppImage may still be waiting for its ready signal.
func releaseResidentHotkeys(main, search map[string]bool, paste map[string]map[string]bool, unregister func(string)) {
	clearKeys := func(keys map[string]bool) {
		for key := range keys {
			unregister(key)
		}
		clear(keys)
	}
	clearKeys(main)
	clearKeys(search)
	for _, keys := range paste {
		clearKeys(keys)
	}
}

// Keep old registrations until both new native claims and persistence succeed.
func changeMainHotkeys(registered map[string]bool, raw string, register func(string) error, unregister func(string), save func() error) error {
	wanted := make(map[string]bool)
	for _, key := range strings.FieldsFunc(raw, func(r rune) bool { return r == '\r' || r == '\n' }) {
		key = mainShortcutName(key)
		if key != "" {
			wanted[key] = true
		}
	}
	if len(raw) > maxMainHotkeyBytes || len(wanted) > 16 {
		return errors.New("InvalidShortcut")
	}
	added := make([]string, 0, len(wanted))
	rollback := func() {
		for _, key := range added {
			unregister(key)
		}
	}
	for key := range wanted {
		if !registered[key] {
			if err := register(key); err != nil {
				rollback()
				return err
			}
			added = append(added, key)
		}
	}
	if err := save(); err != nil {
		rollback()
		return err
	}
	for key := range registered {
		if !wanted[key] {
			unregister(key)
			delete(registered, key)
		}
	}
	for _, key := range added {
		registered[key] = true
	}
	return nil
}

func persistMainHotkeys(owner *client.Client, hotkeys string, scope protocol.LibraryStateParams) error {
	keys := strings.FieldsFunc(hotkeys, func(r rune) bool { return r == '\r' || r == '\n' })
	for i := range keys {
		keys[i] = mainShortcutName(keys[i])
	}
	hotkeys = strings.Join(keys, "\n")
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	var result protocol.OperationResult
	err := owner.DesktopCall(ctx, protocol.MethodDesktopHotkeyMainSet, protocol.MainHotkeyParams{
		ServiceInstanceId: scope.ServiceInstanceId, ExpectedEpoch: scope.ExpectedEpoch, Hotkeys: hotkeys,
	}, "OperationResult", &result)
	if err == nil && !result.Performed {
		return client.ErrProtocol
	}
	return err
}

// Run on the resident UI thread, which owns every desktop global shortcut.
func testNativeHotkey(hotkey string) error {
	if hotkey == "" {
		return nil
	}
	if len(hotkey) > 128 || strings.ContainsAny(hotkey, "\r\n\x00") {
		return errors.New("InvalidShortcut")
	}
	// Register rejects an existing local claim without changing its callback.
	// Only a claim created by this probe may be released here.
	if err := registerMainShortcut(hotkey, func() {}); err != nil {
		return err
	}
	unregisterMainShortcut(hotkey)
	return nil
}
