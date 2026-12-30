package standalone

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/qiyuanhuakai/dezirclip/tools/internal/artifact"
)

func run(root string, env []string, command string, args ...string) error {
	cmd := exec.Command(command, args...)
	cmd.Dir = root
	cmd.Env = append(os.Environ(), env...)
	cmd.Stdout, cmd.Stderr = os.Stderr, os.Stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("%s: %w", command, err)
	}
	return nil
}

func build(root string, t artifact.Target, packageOnly bool) (string, error) {
	dir := filepath.Join(root, ".harness", "cli-target", t.String())
	if err := os.MkdirAll(dir, 0755); err != nil {
		return "", err
	}
	bin := filepath.Join(dir, t.Triple(), "release", "dzc"+t.Exe())
	if t.OS == "linux" {
		if !t.Native() {
			return "", errors.New("standalone Linux builds require the corresponding Linux architecture")
		}
		return bin, linuxBuild(root, dir, t, packageOnly)
	}
	if runtime.GOOS != "windows" {
		return "", errors.New("Windows packages need an MSVC host or --binary")
	}
	if linker, err := exec.LookPath("link.exe"); err == nil && strings.HasSuffix(strings.ToLower(filepath.ToSlash(linker)), "/usr/bin/link.exe") {
		return "", errors.New("GNU link shadows the MSVC linker")
	}
	cargo := func(args ...string) error {
		args = append(args, "--release", "--locked", "--no-default-features", "--target", t.Triple(), "--target-dir", dir)
		return run(root, []string{"CARGO_ENCODED_RUSTFLAGS=-C\x1ftarget-feature=+crt-static", "CARGO_BUILD_JOBS=4"}, "cargo", args...)
	}
	if err := cargo("build", "-p", "dzc-cli", "--bin", "dzc"); err != nil {
		return "", err
	}
	if !packageOnly {
		before, err := artifact.HashFile(bin)
		if err != nil {
			return "", err
		}
		if err := cargo("check", "-p", "dzc-cli", "--lib", "--bin", "dzc"); err != nil {
			return "", err
		}
		if t.Native() {
			if err := cargo("test", "-p", "dzc-cli", "--lib", "--bin", "dzc"); err != nil {
				return "", err
			}
			if err := cargo("test", "-p", "dzc-core", "-p", "dzc-platform", "-p", "dzc-protocol", "--lib"); err != nil {
				return "", err
			}
		}
		after, err := artifact.HashFile(bin)
		if err != nil || before != after {
			return "", errors.New("development tests replaced the standalone executable")
		}
	}
	return bin, nil
}

func linuxBuild(root, dir string, t artifact.Target, packageOnly bool) error {
	driver, err := os.Executable()
	if err != nil {
		return err
	}
	active, err := exec.Command("rustup", "show", "active-toolchain").Output()
	if err != nil || len(strings.Fields(string(active))) == 0 {
		return errors.New("rustup toolchain required")
	}
	home, err := exec.Command("rustup", "show", "home").Output()
	if err != nil {
		return err
	}
	cargo, err := exec.LookPath("cargo")
	if err != nil {
		return err
	}
	tools := filepath.Dir(cargo)
	cache := os.Getenv("CARGO_HOME")
	if cache == "" {
		cache = filepath.Dir(tools)
	}
	image := "dezirclip-cli-builder:almalinux8"
	if err := run(root, nil, "docker", "build", "-t", image, "-f", "scripts/compat/almalinux8.Dockerfile", "scripts/compat"); err != nil {
		return err
	}
	args := []string{"run", "--rm", "--user", fmt.Sprintf("%d:%d", os.Getuid(), os.Getgid()),
		"-v", root + ":/source:ro", "-v", dir + ":/target", "-v", strings.TrimSpace(string(home)) + ":/rustup:ro", "-v", tools + ":/rust-tools:ro",
		"-v", "dzc-cli-cargo-almalinux8:/cargo", "-e", "RUSTUP_HOME=/rustup", "-e", "RUSTUP_TOOLCHAIN=" + strings.Fields(string(active))[0],
		"-e", "CARGO_HOME=/cargo", "-e", "CARGO_TARGET_DIR=/target", "-e", "CARGO_BUILD_JOBS=4", "-e", "HOME=/work/home",
		"-e", "PATH=/rust-tools:/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin", "-e", "DZC_BUILD_TARGET=" + t.Triple(),
		"-e", fmt.Sprintf("DZC_CLI_PACKAGE_ONLY=%t", packageOnly)}
	seed := filepath.Join(cache, "registry")
	if stat, err := os.Stat(seed); err == nil && stat.IsDir() {
		args = append(args, "-v", seed+":/registry-seed:ro")
	}
	if revision := os.Getenv("DZC_BUILD_REVISION"); revision != "" {
		git := exec.Command("git", "rev-parse", "HEAD")
		git.Dir = root
		sha, err := git.Output()
		if err != nil || !artifact.IsRevision(revision) || strings.TrimSpace(string(sha)) != revision || os.Getenv("GITHUB_ACTIONS") != "true" || os.Getenv("GITHUB_SHA") != revision {
			return errors.New("container provenance requires the matching Actions checkout")
		}
		args = append(args, "-e", "DZC_BUILD_REVISION="+revision, "-e", "GITHUB_SHA="+revision, "-e", "GITHUB_ACTIONS=true", "-e", "DZC_BUILD_SOURCE_ROOT=/source")
	}
	args = append(args, "-v", driver+":/dzc-dev:ro", image, "/dzc-dev", "guard", "run", "bash", "/source/scripts/compat/build-standalone.sh")
	return run(root, nil, "docker", args...)
}

func runtimeMatrix(root, archive, revision string) error {
	if runtime.GOOS != "linux" || !strings.HasSuffix(archive, ".tar.gz") {
		return errors.New("Linux archive and native Linux runner required")
	}
	tool, err := os.Executable()
	if err != nil {
		return err
	}
	for _, image := range []string{"almalinux:8", "ubuntu:22.04", "debian:bookworm-slim"} {
		args := []string{"run", "--rm", "-v", root + ":/source:ro", "-v", tool + ":/dzc-dev:ro", "-v", filepath.Dir(archive) + ":/artifacts:ro"}
		if image != "almalinux:8" {
			args = append(args, "--mount", "type=bind,src=/etc/ssl/certs/ca-certificates.crt,dst=/run/dzc-apt-ca.pem,readonly")
		}
		args = append(args, image, "bash", "/source/scripts/compat/standalone-runtime.sh", "/artifacts/"+filepath.Base(archive), revision)
		if err := run(root, nil, "docker", args...); err != nil {
			return fmt.Errorf("%s: %w", image, err)
		}
	}
	return nil
}
