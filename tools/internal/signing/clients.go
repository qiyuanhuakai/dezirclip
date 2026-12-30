package signing

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/MoeForge/moego/json"
	"github.com/qiyuanhuakai/dezirclip/tools/internal/version"
)

// Pinned release sources. Use a full checkout or fetch these exact commits
// before the read-only acceptance job. No historical build scripts are run.
var clients = []struct{ version, revision, config string }{
	{"0.3.3", "522da9db643d618a04cc9f2bb061d81eed27aae6", "src-tauri/tauri.conf.json"},
	{"0.4.4", "8f73703a6de21cdb4dae2457a0b2f0e796660eac", "packaging/desktop.json"},
}

type Fixture struct {
	Path, Version, Public, Signature string
}

func clientEnvironment(env []string) []string {
	clean := make([]string, 0, len(env))
	for _, item := range env {
		key, _, _ := strings.Cut(item, "=")
		if !signingVariable(key) {
			clean = append(clean, item)
		}
	}
	return clean
}

// TestClients builds the entire historical desktop test package with an
// additional test file. The actual updater implementation stays unmodified.
func TestClients(root string, fixtures []Fixture) error {
	if len(fixtures) == 0 {
		return errors.New("no updater compatibility fixtures")
	}
	if hasSigningCredentials() {
		return errors.New("client verification must run without signing credentials")
	}
	public, err := Config(root)
	if err != nil {
		return err
	}
	pinned, err := Public(public)
	if err != nil {
		return err
	}
	tmp, err := os.MkdirTemp("", "dzc-client-check-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	write := func(name string, value any) error {
		b, err := json.Marshal(value)
		if err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(tmp, name), b, 0600)
	}
	if err := write("fixtures.json", fixtures); err != nil {
		return err
	}
	run := func(dir, name string, args ...string) error {
		cmd := exec.Command(name, args...)
		cmd.Dir = dir
		cmd.Stdout, cmd.Stderr = os.Stderr, os.Stderr
		cmd.Env = append(clientEnvironment(os.Environ()), "GOWORK=off", "CGO_ENABLED=0", "DZC_SIGNED_FIXTURES="+filepath.Join(tmp, "fixtures.json"))
		return cmd.Run()
	}
	for _, c := range clients {
		dir := filepath.Join(tmp, c.version)
		if err := os.Mkdir(dir, 0700); err != nil {
			return err
		}
		source := filepath.Join(dir, "frozen.tar")
		if err := run(root, "git", "archive", "--format=tar", "--output="+source, c.revision, "clients/go", "frontends/dzc-surface", c.config); err != nil {
			return fmt.Errorf("obtain v%s source: %w", c.version, err)
		}
		if err := run(dir, "tar", "-xf", source); err != nil {
			return err
		}
		b, err := os.ReadFile(filepath.Join(dir, c.config))
		if err != nil {
			return err
		}
		var cfg struct {
			Plugins struct{ Updater struct{ Pubkey string } }
		}
		if err = json.Unmarshal(b, &cfg); err != nil {
			return err
		}
		old, err := Public(cfg.Plugins.Updater.Pubkey)
		if err != nil || !old.Equal(pinned) {
			return fmt.Errorf("v%s updater public key has changed", c.version)
		}
		app := filepath.Join(dir, "frontends", "dzc-surface")
		overlay := map[string]any{"Replace": map[string]string{filepath.Join(app, "cmd", "dzc-desktop", "release_compat_test.go"): filepath.Join(root, "tests", "update", "release_compat_test.go")}}
		if err := write("overlay.json", overlay); err != nil {
			return err
		}
		if err := run(app, "go", "test", "-mod=readonly", "-overlay="+filepath.Join(tmp, "overlay.json"), "-run", "^TestSignedReleaseCompatibility$", "-count=1", "-timeout=4m", "./cmd/dzc-desktop"); err != nil {
			return fmt.Errorf("v%s updater: %w", c.version, err)
		}
		fmt.Fprintf(os.Stderr, "v%s (%s) Native updater verified %d signed payloads\n", c.version, c.revision, len(fixtures))
	}
	return nil
}

func VerifyClients(root string, args []string) error {
	opts := flag.NewFlagSet("verify-clients", flag.ContinueOnError)
	keyFile := opts.String("public-key", "", "disposable rehearsal key")
	tag := opts.String("version", "", "artifact version")
	if err := opts.Parse(args); err != nil {
		return err
	}
	v, err := version.Parse(*tag)
	if err != nil {
		return err
	}
	key, err := Config(root)
	if err != nil {
		return err
	}
	if *keyFile != "" {
		b, err := os.ReadFile(*keyFile)
		if err != nil {
			return err
		}
		key = strings.TrimSpace(string(b))
	}
	pk, err := Public(key)
	if err != nil {
		return err
	}
	var fixtures []Fixture
	for _, arg := range opts.Args() {
		file, err := filepath.Abs(arg)
		if err != nil {
			return err
		}
		if err := pk.VerifyFile(file, v.Version); err != nil {
			return err
		}
		sig, err := os.ReadFile(file + ".sig")
		if err != nil {
			return err
		}
		fixtures = append(fixtures, Fixture{file, v.Version, key, string(sig)})
	}
	if err := TestClients(root, fixtures); err != nil {
		return err
	}
	return json.NewEncoder(os.Stdout).Encode(map[string]any{"clients": len(clients), "verified": len(fixtures), "version": v.Version})
}
