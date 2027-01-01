// Package upgrade owns the immutable inputs shared by installer tests,
// historical Native updaters and the release evidence verifier.
package upgrade

import (
	"strings"

	"golang.org/x/mod/semver"
)

const (
	// Named only for the archived Windows replay and its legacy packaging.
	Dual      = "0.3.3"
	PreModule = "0.4.4"
)

type Checkpoint struct {
	Version, Revision, SealSHA256 string
	Schema, Database              int
}

func (c Checkpoint) Tag() string { return "v" + c.Version }

func (c Checkpoint) Config() string {
	if c.Version == Dual {
		return "src-tauri/tauri.conf.json"
	}
	return "packaging/desktop.json"
}

// Append a row only after reading back the public seal and the peeled tag.
// A pre-release is a bridge to its matching final only. It never replaces a
// stable checkpoint, and a release must never download itself as an input.
var checkpoints = [...]Checkpoint{
	{Dual, "522da9db643d618a04cc9f2bb061d81eed27aae6", "f38c585f2e1959bff8b83ebcf89ed1ac3e25cd5250798f2512ae5a6e474c550d", 1, 24},
	{PreModule, "8f73703a6de21cdb4dae2457a0b2f0e796660eac", "6a039be6d282a5e061c7683898ebbaf9a957121c419ed154a7e8ef53bbb999a3", 1, 25},
	{"0.5.0-rc.4", "075cbdf4ca9cc5deda2bea0f0babb4feb66e5805", "2a4f07e142a06574074209e8f0d4d75c42672fee27206e2145faad2f88493ff6", 2, 25},
	{"0.5.0", "9f0905a830d22bcfb91503eaedc53cca1560b8df", "e974c217d6d5d48254139da144030d4babdb08eda12655da9bdf8f1f5ac8ec9f", 2, 25},
}

func Lookup(version string) (Checkpoint, bool) {
	for _, c := range checkpoints {
		if c.Version == version {
			return c, true
		}
	}
	return Checkpoint{}, false
}

// For returns the required inputs in deterministic receipt order, using
// unprefixed versions throughout. Invalid candidates admit no inputs.
func For(version string) []Checkpoint {
	tag := "v" + version
	if semver.Canonical(tag) != tag {
		return nil
	}
	var inputs []Checkpoint
	for _, c := range checkpoints {
		if semver.Compare(c.Tag(), tag) >= 0 {
			continue
		}
		if pre := semver.Prerelease(c.Tag()); pre != "" && strings.TrimSuffix(c.Tag(), pre) != tag {
			continue
		}
		inputs = append(inputs, c)
	}
	return inputs
}

func Versions(version string) []string {
	var versions []string
	for _, c := range For(version) {
		versions = append(versions, c.Version)
	}
	return versions
}
