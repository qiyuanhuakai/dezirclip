package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// Launch the actual signed bundle with the updater's readiness pipe. Its
// verification profile is disposable and never asks for new permissions.
func TestMacBundleWindow(t *testing.T) {
	app := os.Getenv("DZC_TEST_MAC_APP")
	if app == "" {
		t.Skip("requires packaged app")
	}
	root := os.Getenv("RUNNER_TEMP")
	if !hostedVerification() || root == "" || app != filepath.Join(root, "checked", "DezirClip.app") {
		t.Fatal("requires the checked DMG on a disposable runner")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 180*time.Second)
	defer cancel()
	result := filepath.Join(t.TempDir(), "editor-result.txt")
	editor := exec.CommandContext(ctx, filepath.Join(root, "dzc-paste-editor"), result)
	editor.Stderr = os.Stderr
	if err := editor.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		_ = editor.Process.Kill()
		_ = editor.Wait()
	}()
	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	defer writer.Close()
	child := macUpdateLaunch(ctx, app, "--verify-bundle", writer)
	child.Stdout = os.Stdout
	child.Env = append(child.Env, "DZC_TEST_EDITOR_PID="+strconv.Itoa(editor.Process.Pid), "DZC_TEST_EDITOR_OUTPUT="+result)
	if err := child.Run(); err != nil {
		t.Fatal(err)
	}
	writer.Close()
	ready, err := io.ReadAll(io.LimitReader(reader, int64(len(mygoUpdateWindowMarker)+1)))
	if err != nil || string(ready) != mygoUpdateWindowMarker {
		t.Fatalf("missing update window confirmation: %q %v", ready, err)
	}
}

func TestMacUpdateSigningRequirement(t *testing.T) {
	const requirement = `identifier "io.github.qiyuanhuakai.dezirclip.mygo" and anchor apple generic and certificate leaf[subject.OU] = "ABCDE12345"`
	for _, tc := range []struct {
		description, expected string
		invalid               bool
	}{
		{"Signature=adhoc\ndesignated => cdhash H\"abcd\"\n", "", false},
		{"Authority=Developer ID Application\ndesignated => " + requirement + "\n", requirement, false},
		{"Authority=Developer ID Application\n", "", true},
		{"", "", true},
	} {
		value, err := macUpdateRequirement(tc.description)
		if value != tc.expected || errors.Is(err, errUpdateVerification) != tc.invalid {
			t.Fatalf("unexpected signing continuity check: %q %v", value, err)
		}
	}
}

func TestMacUpdateSignerOnSystemBinaries(t *testing.T) {
	// Use installed Apple-signed executables to exercise real stable
	// requirements without a distribution certificate on branch builds.
	const installed = "/usr/bin/codesign"
	if err := verifyMacSigner(t.Context(), installed, installed); err != nil {
		t.Fatalf("matching designated requirement rejected: %v", err)
	}
	if err := verifyMacSigner(t.Context(), installed, "/usr/bin/plutil"); !errors.Is(err, errUpdateVerification) {
		t.Fatal("accepted a different identifier from the same signer")
	}
}

func TestMacUpdateRollback(t *testing.T) {
	for _, failure := range []error{nil, errUpdateInstall, errMacStartPending} {
		root := t.TempDir()
		target, candidate := filepath.Join(root, "live"), filepath.Join(root, "staged")
		if err := os.Mkdir(target, 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.Mkdir(candidate, 0700); err != nil {
			t.Fatal(err)
		}
		before, _ := os.Stat(target)
		calls := 0
		err := swapMacUpdate(target, candidate, func() { os.RemoveAll(candidate) }, func(string) error {
			calls++
			if calls == 1 {
				return failure
			}
			return nil
		})
		live, statErr := os.Stat(target)
		_, backupErr := os.Stat(candidate)
		rollback := failure == errUpdateInstall
		if !errors.Is(err, failure) || statErr != nil || os.SameFile(before, live) != rollback ||
			(calls == 2) != rollback || (backupErr == nil) != (failure == errMacStartPending) {
			t.Fatalf("failure=%v err=%v calls=%d backup=%v", failure, err, calls, backupErr)
		}
	}
}

func TestSignedMacDMG(t *testing.T) {
	image := os.Getenv("DZC_TEST_MAC_DMG")
	if image == "" {
		t.Skip("requires packaged DMG")
	}
	nativeUpdaterPublicKey = os.Getenv("DZC_TEST_MAC_PUBLIC_KEY")
	t.Cleanup(func() { nativeUpdaterPublicKey = "" })
	version := os.Getenv("DZC_TEST_MAC_VERSION")
	sig, err := os.ReadFile(image + ".sig")
	if err != nil {
		t.Fatal(err)
	}
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	download, err := os.MkdirTemp(root, ".dezirclip-mygo-update-")
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(download, filepath.Base(image))
	data, err := os.ReadFile(image)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	req := mygoInstallRequest{Path: path, Version: version, Signature: string(sig), Support: "updater_support_dmg"}
	if !hostedVerification() {
		t.Fatal("disposable runner required")
	}
	app, err := filepath.EvalSymlinks(os.Getenv("DZC_TEST_MAC_APP"))
	expected, resolveErr := filepath.EvalSymlinks(filepath.Join(os.Getenv("RUNNER_TEMP"), "checked", "DezirClip.app"))
	if err != nil || resolveErr != nil || app != expected {
		t.Fatal("test app must be the checked DMG copy")
	}
	profile := filepath.Join(os.Getenv("HOME"), "Library/Application Support/DezirClip/profile/profile-id")
	before, err := os.ReadFile(profile)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		// Only the child launched by this test may be terminated.
		pids, _ := exec.Command("/usr/bin/pgrep", "-P", strconv.Itoa(os.Getpid()), "-x", "DezirClip").Output()
		for _, item := range strings.Fields(string(pids)) {
			pid, err := strconv.Atoi(item)
			if err == nil && pid > 1 {
				proc, err := os.FindProcess(pid)
				if err == nil {
					_ = proc.Kill()
				}
			}
		}
	})
	handoff, err := stageMacUpdate(req, app)
	if err != nil {
		t.Fatal(err)
	}
	if err = handoff.finish(); err != nil {
		t.Fatal(err)
	}
	after, err := os.ReadFile(profile)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatal("profile was replaced")
	}
	if err = verifyMacBundle(context.Background(), app, version+"-wrong"); !errors.Is(err, errUpdateVerification) {
		t.Fatal(err)
	}
	data[0] ^= 1
	if err = os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = stageMacUpdate(req, app); !errors.Is(err, errUpdateVerification) {
		t.Fatal("tampered DMG accepted")
	}
}
