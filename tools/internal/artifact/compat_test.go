package artifact

import (
	"bytes"
	"os"
	"runtime"
	"strings"
	"testing"
)

func TestMachinesAndRevision(t *testing.T) {
	path, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, os := range []string{"linux", "windows", "darwin"} {
		for _, cpu := range []string{"x86_64", "aarch64"} {
			target := Target{os, cpu}
			got, err := Parse(target.Triple())
			if err != nil || got != target {
				t.Fatal(got, err)
			}
			if (Machine(data, target) == nil) != target.Native() {
				t.Errorf("machine decision for %s on %s/%s", target, runtime.GOOS, runtime.GOARCH)
			}
			for _, bad := range [][]byte{data[:6], data[:32], []byte("#!/bin/sh\nexit 0"), bytes.Repeat([]byte("MZ"), 40)} {
				if Machine(bad, target) == nil {
					t.Errorf("accepted truncated %s", target)
				}
			}
		}
	}
	revision := strings.Repeat("a", 40)
	marker := []byte("compiled " + revision)
	if CheckRevision(marker, revision) != nil || CheckRevision(marker, revision[:12]) == nil || CheckRevision(marker, strings.Repeat("b", 40)) == nil {
		t.Fatal("bad source match")
	}
}
func TestStandaloneLimits(t *testing.T) {
	for name, ok := range map[string]bool{"GLIBC_2.2.5": true, "GLIBC_2.28": true, "GLIBC_2.28.1": false, "GLIBC_2.29": false, "GLIBC_PRIVATE": false, "GLIBC_2.z": false, "GLIBC_20.1": false, "GLIBC_2.9": true} {
		if compatibleGLIBC(name) != ok {
			t.Errorf("wrong decision for %s", name)
		}
	}
	for name, want := range map[string]bool{"MSVCRT.dll": true, "vcruntime140_1.dll": true, "api-ms-win-crt-math-l1-1-0.dll": true, "USER32.dll": false, "msvcp140.dll": true} {
		if crt.MatchString(name) != want {
			t.Errorf("wrong decision for %s", name)
		}
	}
}
func TestInfo(t *testing.T) {
	rev := strings.Repeat("1", 40)
	target, _ := Parse("linux-x86_64")
	b := strings.ReplaceAll(`{"metadata_version":1,"component":"cli","component_version":"0.5.0","build_id":"0.5.0@REV","source_revision":"REV","source_state":"verified_checkout","revision_origin":"explicit_checkout","target":"x86_64-unknown-linux-gnu","protocol_version":{"major":1,"minor":0},"database_schema_version":25,"linked_components":[{"component":"dzc-core","version":"0.5.0"},{"component":"dzc-host","version":"0.5.0"},{"component":"dzc-platform","version":"0.5.0"},{"component":"dzc-protocol","version":"0.5.0"}]}`, "REV", rev)
	check := func(body string) error { return CheckInfo([]byte(body), "cli", "0.5.0", rev, target) }
	if err := check(b); err != nil {
		t.Fatal(err)
	}
	for _, edit := range [][2]string{{"dzc-core", "dzc-host"}, {"verified_checkout", "dirty"}, {"25", "24"}, {"x86_64", "aarch64"}, {`,"minor":0`, ""}, {"0.5.0@", "wrong@"}, {`"component":`, `"extra":true,"component":`}} {
		if check(strings.Replace(b, edit[0], edit[1], 1)) == nil {
			t.Errorf("ignored change %s", edit[0])
		}
	}
}
