package acceptance

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/MoeForge/moego/json"
	"github.com/qiyuanhuakai/dezirclip/tools/internal/artifact"
	"github.com/qiyuanhuakai/dezirclip/tools/internal/upgrade"
)

// Packages contains only the identity and verified inventory. Neither
// signing credentials nor a user's profile is passed to any child.
type Packages struct {
	Dir, Version, Revision, Desktop, Module string
	Files                                   map[string]string
}

func (p Packages) member(ext string) (string, error) {
	name := ""
	for n := range p.Files {
		if strings.HasSuffix(n, ext) {
			if name != "" || !filepath.IsLocal(n) || filepath.Base(n) != n {
				return "", errors.New("ambiguous input")
			}
			name = n
		}
	}
	if name == "" {
		return "", fmt.Errorf("missing %s in %s", ext, p.Version)
	}
	path := filepath.Join(p.Dir, name)
	got, e := artifact.HashFile(path)
	if e != nil || got != p.Files[name] {
		return "", fmt.Errorf("bad digest for %s", name)
	}
	return path, nil
}

type packageTest struct {
	*suite
	target   artifact.Target
	current  Packages
	previous []Packages
	fixture  string
}

var testPackages func(*packageTest) error
var packageWorker func(string) error

func PackageChild(name string) error {
	if packageWorker == nil {
		return errors.New("unsupported package sandbox")
	}
	return packageWorker(name)
}
func validPredecessors(version string, previous []Packages) bool {
	required := upgrade.For(version)
	if len(required) == 0 || len(previous) != len(required) {
		return false
	}
	for i, c := range required {
		p := previous[i]
		if p.Version != c.Version || p.Revision != c.Revision ||
			(p.Module != "") != (c.Schema == 2) || (p.Desktop != "") != (c.Schema == 2) {
			return false
		}
	}
	return true
}

func VerifyPackages(root string, t artifact.Target, current Packages, previous []Packages) error {
	if !t.Native() || testPackages == nil || current.Module == "" || !validPredecessors(current.Version, previous) {
		return errors.New("missing native and upgrade inputs")
	}
	return verifyInstall(root, t, current, previous)
}

func ReplayWindowsUpgrade(root string, t artifact.Target, current, previous Packages) error {
	if !t.Native() || t.OS != "windows" || testPackages == nil || previous.Version != upgrade.Dual || current.Version != upgrade.PreModule || current.Module != "" {
		return errors.New("not the historical Windows Native upgrade pair")
	}
	return verifyInstall(root, t, current, []Packages{previous})
}

func verifyInstall(root string, t artifact.Target, current Packages, previous []Packages) error {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
	defer cancel()
	f := os.Getenv("DZC_PROFILE_FIXTURE")
	if f == "" {
		f = filepath.Join(root, "target", "debug", "examples", suffix("profile_fixture"))
	}
	if info, err := os.Stat(f); err != nil || !info.Mode().IsRegular() || !filepath.IsAbs(f) {
		return errors.New("build the profile_fixture example first")
	}
	return testPackages(&packageTest{&suite{Context: ctx, root: root, version: current.Version}, t, current, previous, f})
}

const retainedMarker = "dzctestretainedhistory"

// Only the real profile names trigger a pre-upgrade checkpoint. Keep the
// previous executable to prove the live DB rejects downgrade and a separate
// restored snapshot is still usable by that exact program.
func (c *cliCheck) beginUpgrade() {
	if c.first != nil {
		return
	}
	c.p.db = filepath.Join(c.p.dir, "资料-Ω", "clipboard.db")
	c.step("create Unicode profile", os.Mkdir(filepath.Dir(c.p.db), 0700))
	c.p.env = append(c.p.env, "DEZIRCLIP_DB_PATH="+c.p.db)
	c.step("preserve old CLI", copyOne(c.exe, filepath.Join(c.p.dir, suffix("previous")), 0700))
	c.seedUpgrade()
}
func (c *cliCheck) afterUpgrade(from string) {
	c.retained(true)
	type state struct {
		Summary  struct{ Version int }
		Recovery []struct{ Directory string }
	}
	var result state
	c.step("list snapshots", json.Unmarshal([]byte(c.call("profile", "list", "--directory", filepath.Dir(c.p.db), "--json")), &result))
	c.check(result.Summary.Version == 25, "unexpected live database format")
	baseline, known := upgrade.Lookup(from)
	if !known || (baseline.Database != 24 && baseline.Database != 25) {
		c.check(false, "unrecognized upgrade schema for "+from)
		return
	}
	if baseline.Database == 25 {
		c.check(len(result.Recovery) == 0, "unexpected second migration of format 25")
		return
	}
	c.check(len(result.Recovery) == 1, "expected a single format 24 snapshot")
	if c.first != nil {
		return
	}
	snapshot := result.Recovery[0].Directory
	var verified struct {
		Verified bool
		Summary  struct{ Version int }
	}
	c.step("verify", json.Unmarshal([]byte(c.call("profile", "verify", snapshot, "--json")), &verified))
	c.check(verified.Verified && verified.Summary.Version == 24, "invalid format 24 snapshot")
	old := filepath.Join(c.p.dir, suffix("previous"))
	c.run(nil, "", 1, old, "list", "1", "--json")
	dst := filepath.Join(c.p.dir, "restored")
	r := c.call("profile", "recover", snapshot, "--output", dst, "--json")
	c.check(strings.Contains(r, "\"active_directory_changed\":false"), "active profile moved during recovery")
	c.run(nil, "", 1, c.exe, "profile", "recover", snapshot, "--output", dst, "--json")
	out := c.run([]string{"DEZIRCLIP_DB_PATH=" + filepath.Join(dst, "clipboard.db")}, "", 0, old, "search", retainedMarker, "--metadata", "--json")
	c.check(strings.Count(out, retainedMarker) == 1, "old client could not read a verified independent recovery")
	c.retained(true)
}

// Same one-pixel image as dzc-host's capture fixture. Compare the complete
// original, including its PNG encoding, after every package transaction.
const upgradeImage = "data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR4nGMwTpv5HwAENAIyWy0K4AAAAABJRU5ErkJggg=="

func upgradeMainHotkeys() string {
	if runtime.GOOS == "windows" {
		return "Ctrl+Shift+F8\nSuper+V"
	}
	return "Ctrl+Shift+F8"
}

func (c *cliCheck) seedUpgrade() {
	c.db("init")
	c.call("add", retainedMarker)
	c.call("pin", "1", "--quiet")
	c.call("tag", "add", "1", "migration")
	// Let the actual predecessor create the schema and assign the IDs.
	c.add("保留格式", "html")
	c.call("pin", "2", "--quiet")
	c.add("fixture-file.md", "file")
	// Stdin for --type image expects binary image data. A positional
	// data URL preserves its bytes on previous CLIs as well.
	c.call("add", upgradeImage, "--type", "image")
	c.add("private-never-expose upgrade", "text")
	c.db("mark-sensitive", "5", "sensitive")
	c.db("upgrade-metadata")
	c.db("set", "app.update_channel", "preview", "app.excluded_source_apps", "FixtureBlocked",
		"app.privacy_protection", "true", "app.privacy_protection_custom_rules", "fixture-privacy-match")
	// Exercise both halves of a saved Win+V takeover, without changing
	// Explorer or registering any shortcuts in the installer fixture.
	if runtime.GOOS == "windows" {
		c.db("set", "app.use_win_v_shortcut", "true")
	}
	c.db("set", "app.language", "en", "app.theme", "retro", "app.silent_start", "false", "app.window_pinned", "true",
		"app.window_width", "430", "app.window_height", "500", "app.idle_destroy_enabled", "false", "app.update_auto_check", "false", "app.ocr_enabled", "false", "app.hotkey", upgradeMainHotkeys())
	c.retained(true)
}
func (c *cliCheck) retained(installed bool) {
	if installed {
		result := c.rows("search", retainedMarker, "--metadata", "--json")
		c.check(len(result) == 1 && result[0].ID == 1 && result[0].Pinned && result[0].Preview == retainedMarker && len(result[0].Tags) == 1 && result[0].Tags[0] == "migration", "search did not preserve the tagged and pinned record")
		rows := c.rows("list", "10", "--metadata", "--json")
		c.check(len(rows) == 4 && rows[0].ID == 2 && rows[1].ID == 1 && rows[0].Pinned && rows[1].Pinned, "pin order or sensitive entry visibility changed")
	}
	c.db("retained", retainedMarker)
	c.db("check-upgrade", upgradeImage)
	c.check(c.db("setting", "app.hotkey") == strconv.Quote(upgradeMainHotkeys()) && c.db("setting", "app.silent_start") == `"false"`, "hotkey or launch setting lost")
	if runtime.GOOS == "windows" {
		c.check(c.db("setting", "app.use_win_v_shortcut") == `"true"`, "Win+V preference lost")
	}
	c.check(c.db("setting", "app.language") == `"en"`, "saved language lost")
	c.check(c.db("setting", "app.theme") == `"retro"`, "saved theme lost")
}

func (c *cliCheck) packageInfo(bin, launcher string, p Packages, t artifact.Target) map[string]string {
	hashes := map[string]string{}
	c.exe = filepath.Join(bin, suffix("dzc"))
	for _, pair := range [][2]string{{"dzc", "cli"}, {"dzc-service", "service"}, {"dzc-desktop", "mygo-desktop"}, {t.Module(), "module"}} {
		if c.first != nil {
			break
		}
		name, role := pair[0], pair[1]
		if role != "module" {
			name = suffix(name)
		} else if p.Module == "" {
			continue
		}
		path := filepath.Join(bin, name)
		info, e := os.Lstat(path)
		if e != nil || !info.Mode().IsRegular() {
			c.step(name, errors.New("missing or indirect program file"))
			break
		}
		b, e := os.ReadFile(path)
		c.step(name, e)
		hashes[role] = artifact.Hash(b)
		c.step(name, artifact.Machine(b, t))
		switch role {
		case "module":
			c.check(hashes[role] == p.Module, "installed native module differs from producer")
			c.step(name, t.CheckModule(b, p.Version, p.Revision))
			c.run(nil, "", 0, launcher, "--native-tools-check")
		case "mygo-desktop":
			c.check(p.Desktop == "" || hashes[role] == p.Desktop, "installed desktop differs from producer")
			var info struct {
				Component, Target string
				Version           string `json:"component_version"`
				Revision          string `json:"source_revision"`
				State             string `json:"source_state"`
			}
			c.step(name, json.Unmarshal([]byte(c.run(nil, "", 0, launcher, "--build-info")), &info))
			c.check(info.Component == role && info.Version == p.Version && info.Target == t.Triple() && info.Revision == p.Revision && info.State == "verified_checkout", "desktop identity differs")
		default:
			args := []string{path, "--build-info"}
			if role == "cli" {
				args = []string{path, "build-info", "--json"}
			}
			c.step(name, artifact.CheckInfo([]byte(c.run(nil, "", 0, args...)), role, p.Version, p.Revision, t))
		}
	}
	return hashes
}
