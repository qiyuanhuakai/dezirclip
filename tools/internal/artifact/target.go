// Package artifact validates release files independently of the machine doing
// the inspection. An untrusted binary is never executed by a static check.
package artifact

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"runtime"
	"slices"
	"strings"

	"github.com/MoeForge/moego/json"
	"github.com/MoeForge/moego/regexp"
)

type Target struct{ OS, CPU string }

func Parse(s string) (Target, error) {
	for _, os := range []string{"windows", "linux", "darwin"} {
		for _, cpu := range []string{"x86_64", "aarch64"} {
			t := Target{os, cpu}
			if s == t.String() || s == t.Triple() {
				return t, nil
			}
		}
	}
	return Target{}, fmt.Errorf("unsupported target %q", s)
}
func (t Target) String() string { return t.OS + "-" + t.CPU }
func (t Target) Triple() string {
	return t.CPU + map[string]string{"linux": "-unknown-linux-gnu", "windows": "-pc-windows-msvc", "darwin": "-apple-darwin"}[t.OS]
}
func (t Target) Arch() string { return map[string]string{"aarch64": "arm64", "x86_64": "amd64"}[t.CPU] }
func (t Target) Native() bool { return t.Arch() == runtime.GOARCH && t.OS == runtime.GOOS }
func (t Target) Module() string {
	return map[string]string{"windows": "dzc_native.dll", "darwin": "libdzc_native.dylib", "linux": "libdzc_native.so"}[t.OS]
}

func (t Target) CheckModule(data []byte, version, revision string) error {
	if err := Machine(data, t); err != nil {
		return err
	}
	for _, marker := range []string{"dzc-native-v1:" + version + "@" + revision + ":" + t.Triple(),
		"dzc_native_v1_theme", "dzc_native_v1_matches", "dzc_native_v1_free"} {
		if !bytes.Contains(data, []byte(marker)) {
			return fmt.Errorf("missing native module identity or export %s", marker)
		}
	}
	return nil
}
func (t Target) Exe() string {
	if t.OS == "windows" {
		return ".exe"
	}
	return ""
}

func Hash(b []byte) string { return fmt.Sprintf("%x", sha256.Sum256(b)) }
func HashFile(name string) (string, error) {
	f, err := os.Open(name)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return fmt.Sprintf("%x", h.Sum(nil)), nil
}

var revisionPattern = regexp.MustCompile("^[0-9a-f]{40}$")

func IsRevision(value string) bool { return revisionPattern.MatchString(value) }
func CheckRevision(b []byte, revision string) error {
	if !IsRevision(revision) || !bytes.Contains(b, []byte(revision)) {
		return errors.New("missing or invalid source revision in executable")
	}
	return nil
}

// CheckInfo compares structured runtime evidence, including the component
// inventory. A string found in the executable alone is insufficient here.
func CheckInfo(b []byte, role, version, revision string, t Target) error {
	var info struct {
		Metadata  int                                   `json:"metadata_version"`
		Component string                                `json:"component"`
		Version   string                                `json:"component_version"`
		ID        string                                `json:"build_id"`
		Revision  string                                `json:"source_revision"`
		State     string                                `json:"source_state"`
		Origin    string                                `json:"revision_origin"`
		Target    string                                `json:"target"`
		Protocol  struct{ Major, Minor *int }           `json:"protocol_version"`
		Schema    int                                   `json:"database_schema_version"`
		Linked    []struct{ Component, Version string } `json:"linked_components"`
	}
	d := json.NewDecoder(bytes.NewReader(b))
	d.DisallowUnknownFields()
	if err := d.Decode(&info); err != nil {
		return err
	}
	if d.Decode(new(any)) != io.EOF {
		return errors.New("trailing build information")
	}
	if info.Component != role || info.Version != version || info.Revision != revision || !IsRevision(revision) || info.ID != version+"@"+revision || info.Target != t.Triple() || info.State != "verified_checkout" || info.Origin != "local_git" && info.Origin != "explicit_checkout" {
		return fmt.Errorf("wrong %s release identity for %s %s", role, t, version)
	}
	schema := 25
	if strings.HasPrefix(version, "0.2.") || strings.HasPrefix(version, "0.3.") {
		schema = 24
	}
	if info.Schema != schema || info.Metadata != 1 || info.Protocol.Major == nil || info.Protocol.Minor == nil || *info.Protocol.Major != 1 || *info.Protocol.Minor != 0 {
		return errors.New("incompatible build metadata, schema or protocol")
	}
	names := []string{"dzc-core", "dzc-host", "dzc-platform", "dzc-protocol"}
	if role == "service" {
		names = append(names, "dzc-service")
	}
	var got []string
	for _, entry := range info.Linked {
		if entry.Version != version {
			return fmt.Errorf("wrong linked version for %s", entry.Component)
		}
		got = append(got, entry.Component)
	}
	slices.Sort(got)
	if !slices.Equal(got, names) {
		return errors.New("wrong linked component inventory")
	}
	return nil
}
