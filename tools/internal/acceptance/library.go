package acceptance

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"

	"github.com/MoeForge/moego/json"
)

const desktopModule = "github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface"

func contractTests(cmd *exec.Cmd, required map[string][]string) error {
	var output bytes.Buffer
	cmd.Stdout = &output
	cmd.Stderr = os.Stderr
	result := cmd.Run()
	found := map[string][]string{}
	scanner := bufio.NewScanner(&output)
	scanner.Buffer(make([]byte, 4096), 4<<20)
	for scanner.Scan() {
		var ev struct{ Action, Package, Test, Output string }
		if e := json.Unmarshal(scanner.Bytes(), &ev); e != nil {
			return fmt.Errorf("Go test event: %w", e)
		}
		if result != nil || ev.Action == "build-output" {
			fmt.Fprint(os.Stderr, ev.Output)
		}
		if ev.Test != "" && slices.Contains([]string{"pass", "fail", "skip"}, ev.Action) {
			key := ev.Package + "." + ev.Test
			found[key] = append(found[key], ev.Action)
		}
	}
	if e := errors.Join(result, scanner.Err()); e != nil {
		return e
	}
	n := 0
	for pkg, names := range required {
		for _, name := range names {
			key := desktopModule + "/" + pkg + "." + name
			if !slices.Equal(found[key], []string{"pass"}) {
				return fmt.Errorf("expected precisely one passing %s, got %v", key, found[key])
			}
			n++
		}
	}
	fmt.Fprintf(os.Stderr, "Verified %d required tests in %s\n", n, desktopModule)
	return nil
}

func controllerTests(s *suite) error {
	cmd := s.command(filepath.Join(s.root, "frontends/dzc-surface"), nil, "go", "test", "-mod=readonly", "-json", "./...")
	return contractTests(cmd, controllerCases)
}

func (s *suite) example(name string) string {
	return filepath.Join(s.root, "target", "debug", "examples", suffix(name))
}

var privateSecrets func(*suite, func([]string) error) error

func library(s *suite) error {
	tmp, err := os.MkdirTemp("", "dzc-library-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	path := filepath.Join(tmp, suffix("mygo-library.test"))
	if err = s.unit("frontends/dzc-surface", "go", "test", "-mod=readonly", "-c", "-o", path, "./cmd/dzc-desktop"); err != nil {
		return err
	}
	for _, n := range []string{"dzc", "dzc-service"} {
		if err = copyOne(s.binary(n), filepath.Join(tmp, suffix(n)), 0700); err != nil {
			return err
		}
	}
	verify := func(env []string) error {
		env = append(env, "DZC_TEST_LIBRARY_VERSION="+s.version)
		if runtime.GOOS == "linux" {
			env = append(env, "DZC_TEST_REQUIRE_OCR=1")
		}
		cmd := s.command(s.root, env, "go", "tool", "test2json", "-t", "-p", desktopModule+"/cmd/dzc-desktop", path,
			"-test.run=^(TestNativeLibraryWithService|TestBundledUpdateChannels|TestDesktopServiceShutdown)$", "-test.v=test2json", "-test.timeout=120s")
		return contractTests(cmd, serviceCases)
	}
	if privateSecrets != nil {
		return privateSecrets(s, verify)
	}
	p, e := scratch()
	if e != nil {
		return e
	}
	defer p.close()
	return verify(p.env)
}

func mediaPreview(s *suite) error {
	return s.unit("", s.example("video_preview_fixture"), filepath.Join(s.root, "scripts", "tests", "two-colors.mp4"))
}
