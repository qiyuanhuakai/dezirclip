package acceptance

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

func privateWindows(which string) func(*suite) error {
	return func(s *suite) error {
		if err := disposableWindows(); err != nil {
			return err
		}
		env := os.Environ()
		switch which {
		case "crash":
			p, e := scratch()
			if e != nil {
				return e
			}
			defer p.close()
			cmd := s.command(p.dir, p.env, s.example("native_crash_fixture"), p.dir)
			if err := cmd.Run(); err == nil || cmd.ProcessState == nil {
				return errors.New("missing native exception")
			}
			data, e := os.ReadFile(filepath.Join(p.dir, "service-native-exit.log"))
			if e != nil {
				return e
			}
			log := strings.ToLower(string(data))
			for _, want := range []string{"code=0xc0000005", "module=", "offset="} {
				if !strings.Contains(log, want) {
					return fmt.Errorf("missing redacted crash field %s", want)
				}
			}
			if strings.Contains(log, strings.ToLower(p.dir)) {
				return errors.New("diagnostic includes a user path")
			}
			return nil
		case "hook":
			p, e := scratch()
			if e != nil {
				return e
			}
			defer p.close()
			path := filepath.Join(p.dir, "middle.test.exe")
			if e = s.unit("frontends/dzc-surface", "go", "test", "-mod=readonly", "-c", "-o", path, "./cmd/dzc-desktop"); e != nil {
				return e
			}
			name := "TestMiddleHookSurvivesBlockedResident"
			cmd := s.command(s.root, append(env, "DZC_TEST_MIDDLE_HOOK=1"), "go", "tool", "test2json", "-t", "-p", desktopModule+"/cmd/dzc-desktop", path, "-test.run=^"+name+"$", "-test.timeout=30s", "-test.v=test2json")
			return contractTests(cmd, map[string][]string{"cmd/dzc-desktop": {name}})
		case "service":
			t, e := s.rustTests("dzc-service", "native-screen")
			if e != nil {
				return e
			}
			_, e = s.oneTest(s.root, append(env, "DZC_TEST_SERVICE="+s.binary("dzc-service")), t.exe, "desktop_protocol_tests::installed_service_serves_desktop_tools_without_a_webview")
			return e
		case "explorer", "leases":
			var features, names []string
			if which == "explorer" {
				env = append(env, "DZC_TEST_RESTART_EXPLORER=1")
				names = []string{"system_settings::explorer_restart_on_disposable_runner"}
			} else {
				env = append(env, "DZC_PRIVATE_LEASE_DISPOSABLE=1", "DZC_PRIVATE_LEASE_DIAGNOSTICS=1", "DZC_PRIVATE_OWNER_FIXTURE_EXE="+s.binary("dzc"))
				features = []string{"ipc"}
				const prefix = "native_clipboard::private_windows::tests::disposable_native_"
				names = []string{prefix + "image_publication", prefix + "lifecycle"}
			}
			tests, err := s.rustTests("dzc-platform", features...)
			if err != nil {
				return err
			}
			for _, name := range names {
				if _, err = s.oneTest(s.root, env, tests.exe, name); err != nil {
					return err
				}
			}
			return nil
		}
		return errors.New("unknown private scenario")
	}
}
