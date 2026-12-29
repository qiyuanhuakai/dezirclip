// Package build assembles the desktop and its Rust companions from a checkout.
package build

import (
	"fmt"
	"os"
	"strings"
)

type Options struct {
	Target                         string
	Debug, HelpersOnly, UseHelpers bool
}
type target struct{ triple, os, arch, ext string }

func resolve(triple string) (target, error) {
	cpu, platform, _ := strings.Cut(triple, "-")
	arch := map[string]string{"x86_64": "amd64", "aarch64": "arm64"}[cpu]
	system := map[string]string{"pc-windows-msvc": "windows", "apple-darwin": "darwin", "unknown-linux-gnu": "linux"}[platform]
	if arch == "" || system == "" {
		return target{}, fmt.Errorf("unsupported desktop target %q", triple)
	}
	t := target{triple: triple, arch: arch, os: system}
	if system == "windows" {
		t.ext = ".exe"
	}
	return t, nil
}

func (t target) cargo(debug bool) []string {
	args := []string{"build", "--locked", "--target", t.triple, "-p", "dzc-native-tools", "--lib"}
	if !debug {
		args = append(args, "--release")
	}
	if t.os == "darwin" {
		return append(args, "-p", "dzc-host", "-p", "dzc-cli", "--bin", "dzc-darwin-host", "--bin", "dzc-offline", "--features", "dzc-host/darwin-helper,dzc-cli/offline-tools")
	}
	return append(args, "-p", "dzc-cli", "-p", "dzc-service", "--bin", "dzc", "--bin", "dzc-service", "--no-default-features", "--features", "dzc-cli/native-screen,dzc-service/native-screen")
}

const identity = "github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/internal/buildinfo"

type expected struct {
	Version  string `json:"component_version"`
	Revision string `json:"source_revision"`
	State    string `json:"source_state"`
	ID       string `json:"build_id"`
	Target   string `json:"target"`
	Patch    string `json:"toolkit_patch_id"`
}

func (t target) desktopArgs(e expected, key, modfile, binary string) []string {
	flags := []string{"-s", "-w"}
	if t.os == "windows" {
		flags = append(flags, "-H=windowsgui")
	}
	if t.os == "linux" && os.Getenv("DZC_APPIMAGE_BUILDER") != "" {
		flags = append(flags, "-r=$ORIGIN/..:$ORIGIN")
	}
	flags = append(flags, "-X", "github.com/egoist/mygo.production=1", "-X", "main.nativeUpdaterPublicKey="+key)
	for _, v := range []string{"Version=" + e.Version, "SourceRevision=" + e.Revision, "SourceState=" + e.State, "BuildID=" + e.ID, "Target=" + e.Target, "ToolkitPatch=" + e.Patch} {
		flags = append(flags, "-X", identity+"."+v)
	}
	return []string{"build", "-mod=readonly", "-modfile=" + modfile, "-trimpath", "-buildvcs=false", "-tags=mygo_nodownload,mygo_noinspector", "-ldflags", strings.Join(flags, " "), "-o", binary, "./cmd/dzc-desktop"}
}
func (t target) env() []string {
	cgo := "0"
	if t.os == "darwin" {
		cgo = "1"
	}
	return []string{"GOOS=" + t.os, "GOARCH=" + t.arch, "CGO_ENABLED=" + cgo, "GOTOOLCHAIN=local", "GOWORK=off", "GOFLAGS="}
}
