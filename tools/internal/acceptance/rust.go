package acceptance

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/MoeForge/moego/json"
	"github.com/qiyuanhuakai/dezirclip/tools/internal/artifact"
)

type rustTests struct {
	exe, xml string
}

func (s *suite) rustTests(pkg string, features ...string) (rustTests, error) {
	args := []string{"cargo", "test", "-p", pkg, "--locked", "--lib", "--no-run", "--message-format=json-render-diagnostics"}
	if len(features) != 0 {
		args = append(args, "--features", strings.Join(features, ","))
	}
	cmd := s.command(s.root, nil, args...)
	cmd.Stderr = os.Stderr
	data, err := cmd.Output()
	if err != nil {
		return rustTests{}, err
	}
	var result rustTests
	for line := range bytes.Lines(data) {
		var item struct {
			Reason, Executable string
			Manifest           string `json:"manifest_path"`
			Target             struct {
				Name string
				Path string `json:"src_path"`
			}
			Profile struct{ Test bool }
		}
		if err = json.Unmarshal(line, &item); err != nil {
			return rustTests{}, err
		}
		if item.Reason != "compiler-artifact" {
			continue
		}
		if item.Executable != "" && item.Profile.Test && filepath.Clean(item.Target.Path) == filepath.Join(s.root, "crates", pkg, "src", "lib.rs") {
			if result.exe != "" {
				return result, errors.New("ambiguous test executable")
			}
			result.exe = item.Executable
		}
		if item.Target.Name == "wayland_protocols" {
			xml := filepath.Join(filepath.Dir(item.Manifest), "protocols/staging/ext-data-control/ext-data-control-v1.xml")
			if result.xml != "" && result.xml != xml {
				return result, errors.New("multiple protocol manifests")
			}
			result.xml = xml
		}
	}
	if result.exe == "" {
		return result, fmt.Errorf("missing Cargo test artifact for %s", pkg)
	}
	hash, err := artifact.HashFile(result.exe)
	if err == nil {
		fmt.Fprintln(os.Stderr, "Test artifact", pkg, hash)
	}
	return result, err
}
func exactOutput(b []byte, name string) error {
	if !bytes.Contains(b, []byte("test result: ok. 1 passed; 0 failed; 0 ignored;")) || !bytes.Contains(b, []byte(name)) {
		return fmt.Errorf("%s did not execute exactly once", name)
	}
	return nil
}
func (s *suite) oneTest(dir string, env []string, exe, name string, prefix ...string) ([]byte, error) {
	runner := *s
	ctx, cancel := context.WithTimeout(s, 70*time.Second)
	defer cancel()
	runner.Context = ctx
	args := append(prefix, exe, "--ignored", "--exact", name, "--nocapture")
	out, err := runner.command(dir, env, args...).CombinedOutput()
	os.Stderr.Write(out)
	if err != nil {
		return out, fmt.Errorf("%s: %w", name, err)
	}
	return out, exactOutput(out, name)
}
func (s *suite) expect(dir string, env []string, in []byte, args ...string) ([]byte, error) {
	runner := *s
	ctx, cancel := context.WithTimeout(s, 30*time.Second)
	defer cancel()
	runner.Context = ctx
	cmd := runner.command(dir, env, args...)
	if in != nil {
		cmd.Stdin = bytes.NewReader(in)
	}
	cmd.Stderr = os.Stderr
	b, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("%s (%s): %w", filepath.Base(args[0]), strings.Join(args[1:], " "), err)
	}
	return b, nil
}
