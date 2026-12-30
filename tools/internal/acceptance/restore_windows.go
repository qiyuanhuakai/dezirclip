package acceptance

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"golang.org/x/sys/windows/registry"
)

// The installed helper uses HKCU. Never exercise it against an operator's
// profile, and restore even the disposable runner's original values on exit.
func saveClipboardValue(k registry.Key, name string) (func() error, error) {
	_, kind, err := k.GetValue(name, nil)
	if errors.Is(err, registry.ErrNotExist) {
		return func() error {
			if err := k.DeleteValue(name); !errors.Is(err, registry.ErrNotExist) {
				return err
			}
			return nil
		}, nil
	}
	if err != nil {
		return nil, err
	}
	switch kind {
	case registry.DWORD:
		v, _, err := k.GetIntegerValue(name)
		return func() error { return k.SetDWordValue(name, uint32(v)) }, err
	case registry.SZ:
		v, _, err := k.GetStringValue(name)
		return func() error { return k.SetStringValue(name, v) }, err
	default:
		return nil, fmt.Errorf("refusing to replace registry type %d for %s", kind, name)
	}
}

func (s *suite) checkSystemRestore(root, setup string, verify, uninstall func() error) (result error) {
	if err := disposableWindows(); err != nil {
		return err
	}
	const (
		ownership = `Software\io.github.qiyuanhuakai.dezirclip\SystemSettingsOwnership\v1`
		history   = "EnableClipboardHistory"
		cloud     = "EnableCloudClipboard"
		keys      = "DisabledHotkeys"
	)
	var receipts, clipboard, explorer registry.Key
	for dst, path := range map[*registry.Key]string{
		&receipts:  ownership,
		&clipboard: `Software\Microsoft\Clipboard`,
		&explorer:  `Software\Microsoft\Windows\CurrentVersion\Explorer\Advanced`,
	} {
		k, _, err := registry.CreateKey(registry.CURRENT_USER, path, registry.QUERY_VALUE|registry.SET_VALUE|registry.WOW64_64KEY)
		if err != nil {
			return err
		}
		defer k.Close()
		*dst = k
	}
	for name, key := range map[string]registry.Key{history: clipboard, cloud: clipboard, keys: explorer} {
		if _, _, err := receipts.GetValue(name, nil); !errors.Is(err, registry.ErrNotExist) {
			return fmt.Errorf("refusing to overwrite existing ownership of %s", name)
		}
		for _, k := range []registry.Key{receipts, key} {
			restore, err := saveClipboardValue(k, name)
			if err != nil {
				return err
			}
			defer func() { result = errors.Join(result, restore()) }()
		}
	}
	// Real v1 receipt format: history originally absent, cloud changed by
	// the user after takeover, and an existing mixed-case Explorer binding.
	fixture := map[string]string{
		history: `{"version":1,"original":null,"expected":{"value_type":4,"bytes":[0,0,0,0]}}`,
		cloud:   `{"version":1,"original":null,"expected":{"value_type":4,"bytes":[0,0,0,0]}}`,
		keys:    `{"version":1,"original":{"value_type":1,"bytes":[97,0,90,0,0,0]},"expected":{"value_type":1,"bytes":[97,0,90,0,86,0,0,0]}}`,
	}
	if err := errors.Join(clipboard.SetDWordValue(history, 0), clipboard.SetDWordValue(cloud, 1), explorer.SetStringValue(keys, "aZV")); err != nil {
		return err
	}
	for name, receipt := range fixture {
		if err := receipts.SetBinaryValue(name, []byte(receipt)); err != nil {
			return err
		}
	}
	intact := func() error {
		for name, receipt := range fixture {
			v, _, err := receipts.GetBinaryValue(name)
			if err != nil || string(v) != receipt {
				return fmt.Errorf("premature removal of %s ownership", name)
			}
		}
		h, _, e1 := clipboard.GetIntegerValue(history)
		c, _, e2 := clipboard.GetIntegerValue(cloud)
		k, _, e3 := explorer.GetStringValue(keys)
		if e1 != nil || h != 0 || e2 != nil || c != 1 || e3 != nil || k != "aZV" {
			return errors.New("system settings changed before a successful uninstall")
		}
		return verify()
	}
	if err := s.setup(setup, false); err != nil {
		return err
	}
	if err := intact(); err != nil {
		return err
	}
	uninstaller := filepath.Join(root, "uninstall.exe")
	if err := s.heldFile(root, setup, "dzc_native.dll"); err != nil {
		return err
	}
	if err := intact(); err != nil {
		return err
	}
	if err := s.setup(uninstaller, false, "/UPDATE", "_?="+root); err != nil {
		return err
	}
	if err := s.setup(setup, false); err != nil {
		return err
	}
	if err := intact(); err != nil {
		return fmt.Errorf("update handoff: %w", err)
	}
	service := filepath.Join(root, "dzc-service.exe")
	if err := os.Rename(service, service+".absent"); err != nil {
		return err
	}
	rejected := s.setup(uninstaller, true, "_?="+root)
	if err := errors.Join(rejected, os.Rename(service+".absent", service)); err != nil {
		return fmt.Errorf("missing helper: %w", err)
	}
	if err := intact(); err != nil {
		return err
	}
	if err := receipts.SetBinaryValue(history, []byte("malformed")); err != nil {
		return err
	}
	if err := s.setup(uninstaller, true, "_?="+root); err != nil {
		return fmt.Errorf("invalid receipt: %w", err)
	}
	if v, _, err := receipts.GetBinaryValue(history); err != nil || string(v) != "malformed" {
		return errors.New("malformed receipt lost on failure")
	}
	if err := receipts.SetBinaryValue(history, []byte(fixture[history])); err != nil {
		return err
	}
	if err := intact(); err != nil {
		return err
	}
	if err := uninstall(); err != nil {
		return err
	}
	if _, _, err := clipboard.GetValue(history, nil); !errors.Is(err, registry.ErrNotExist) {
		return errors.New("uninstall did not restore absent clipboard history setting")
	}
	if v, _, err := clipboard.GetIntegerValue(cloud); err != nil || v != 1 {
		return errors.New("uninstall overwrote a subsequent cloud clipboard edit")
	}
	if v, _, err := explorer.GetStringValue(keys); err != nil || v != "aZ" {
		return errors.New("uninstall did not restore the original Explorer keys")
	}
	for name := range fixture {
		if _, _, err := receipts.GetValue(name, nil); !errors.Is(err, registry.ErrNotExist) {
			return fmt.Errorf("uninstall retained %s ownership", name)
		}
	}
	fmt.Fprintln(os.Stderr, "Verified update preservation, missing/failed restore helper refusals, retry and ownership-aware Windows settings restoration")
	return nil
}
