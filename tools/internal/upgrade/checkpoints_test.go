package upgrade

import (
	"encoding/hex"
	"slices"
	"testing"

	"golang.org/x/mod/semver"
)

func TestPinnedInputs(t *testing.T) {
	for i, c := range checkpoints {
		if semver.Canonical(c.Tag()) != c.Tag() || (i > 0 && semver.Compare(checkpoints[i-1].Tag(), c.Tag()) >= 0) {
			t.Fatalf("invalid order or duplicate checkpoint %q", c.Version)
		}
		for n, hash := range map[int]string{40: c.Revision, 64: c.SealSHA256} {
			if _, e := hex.DecodeString(hash); len(hash) != n || e != nil {
				t.Fatalf("bad pin for %s", c.Version)
			}
		}
		if c.Database != 24 && c.Database != 25 || c.Schema != 1 && c.Schema != 2 {
			t.Fatalf("unsupported checkpoint %s", c.Version)
		}
	}
}

func TestSelection(t *testing.T) {
	for v, want := range map[string][]string{
		"": nil, "junk": nil, "v1.0.0": nil, "0.3.3": nil,
		"0.4.4":      {Dual},
		"0.5.0-rc.4": {Dual, PreModule},
		"0.5.0":      {Dual, PreModule, "0.5.0-rc.4"},
	} {
		if got := Versions(v); !slices.Equal(got, want) {
			t.Errorf("%s: got %v want %v", v, got, want)
		}
	}
	for _, version := range []string{"0.5.1", "1.0.0-rc.1", "1.0.0"} {
		inputs := Versions(version)
		for _, required := range []string{Dual, PreModule, "0.5.0"} {
			if !slices.Contains(inputs, required) {
				t.Errorf("%s: missing stable upgrade from %s", version, required)
			}
		}
		for _, cp := range For(version) {
			if pre := semver.Prerelease(cp.Tag()); pre != "" && cp.Tag() != "v"+version+pre {
				t.Errorf("%s: stale release candidate %s", version, cp.Version)
			}
		}
	}
}
