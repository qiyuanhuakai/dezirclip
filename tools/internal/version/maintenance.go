package version

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/mod/modfile"
	"golang.org/x/mod/semver"
)

// Explicitly review this set together. The ordinary go.sum files may contain
// several versions. A matching but unused checksum alone is not a pin.
type modulePin struct{ path, version, sum string }

var shared = modulePin{"github.com/MoeForge/moego", "v0.1.0-alpha.6", "h1:2LS6DA8BJCEyulGDmWO9JtoMJgogiLLI2jGL9ANBe0Y="}
var desktopPins = []modulePin{
	shared,
	{"github.com/egoist/mygo", "v1.0.0-beta.17", "h1:j5qlbPG6rjBNHrcHi6UmhK7o+hPoP+S8a2549vn6LSw="},
	{"github.com/qiyuanhuakai/deziro-ui/packages/ui-native", "v0.10.5", "h1:KxJfIpagpCveBfbhx/rH6LJYrKsZsxvB08VoKr2SDzI="},
	{"github.com/qiyuanhuakai/deziro-ui/packages/ui-presets", "v0.10.5", "h1:B3HlWYz4F7epiaiYWR4SFKiTb6UQ9D5wtJG69d3ord8="},
}

func checkModules(dir string, pins []modulePin) error {
	name := filepath.Join(dir, "go.mod")
	raw, err := os.ReadFile(name)
	if err != nil {
		return err
	}
	mod, err := modfile.Parse(name, raw, nil)
	if err != nil {
		return err
	}
	sums, err := os.ReadFile(filepath.Join(dir, "go.sum"))
	if err != nil {
		return err
	}
	for _, pin := range pins {
		matches := 0
		for _, r := range mod.Require {
			if r.Mod.Path == pin.path && r.Mod.Version == pin.version && !r.Indirect {
				matches++
			}
		}
		for _, r := range mod.Replace {
			if r.Old.Path == pin.path {
				return fmt.Errorf("%s: unexpected replacement for %s", name, pin.path)
			}
		}
		for _, r := range mod.Exclude {
			if r.Mod.Path == pin.path && r.Mod.Version == pin.version {
				return fmt.Errorf("%s: excluded %s", name, pin.path)
			}
		}
		found := false
		for line := range strings.Lines(string(sums)) {
			f := strings.Fields(line)
			if len(f) >= 2 && f[0] == pin.path && f[1] == pin.version {
				if found || len(f) != 3 || f[2] != pin.sum {
					return fmt.Errorf("%s: conflicting checksum for %s", dir, pin.path)
				}
				found = true
			}
		}
		if matches != 1 || !found {
			return fmt.Errorf("%s: require %s %s with the reviewed checksum", name, pin.path, pin.version)
		}
	}
	return nil
}

// CheckMaintenance runs in the read-only version gate. version set never
// deletes issue forms. Removal belongs to the first stable 1.0 commit.
func CheckMaintenance(root, v string) error {
	for _, dir := range []string{"clients/go", "tools"} {
		if err := checkModules(filepath.Join(root, dir), []modulePin{shared}); err != nil {
			return err
		}
	}
	if err := checkModules(filepath.Join(root, "frontends/dzc-surface"), desktopPins); err != nil {
		return err
	}
	return checkIssueForm(root, v)
}

func checkIssueForm(root, v string) error {
	if semver.Compare("v"+v, "v1.0.0") < 0 {
		return nil
	}
	const name = ".github/ISSUE_TEMPLATE/feature_request.yml"
	_, err := os.Lstat(filepath.Join(root, name))
	if err == nil {
		return errors.New("retire " + name + " for 1.0 maintenance (see MAINTENANCE.md)")
	}
	if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}
