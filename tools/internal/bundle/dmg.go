package bundle

import (
	"bytes"
	"debug/macho"
	"encoding/binary"
	"encoding/xml"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/qiyuanhuakai/dezirclip/tools/internal/artifact"
	"golang.org/x/mod/semver"
)

func sevenzip() string {
	for _, name := range []string{"7zz", "7z"} {
		if f, e := exec.LookPath(name); e == nil {
			return f
		}
	}
	if runtime.GOOS == "windows" {
		return filepath.Join(os.Getenv("ProgramFiles"), "7-Zip", "7z.exe")
	}
	return "7z"
}

func checkPlist(b []byte, version, source string) error {
	var plist struct {
		XMLName xml.Name `xml:"plist"`
		Dict    struct {
			Nodes []struct {
				XMLName xml.Name
				Value   string `xml:",chardata"`
			} `xml:",any"`
		} `xml:"dict"`
	}
	if e := xml.Unmarshal(b, &plist); e != nil {
		return e
	}
	fields := map[string]string{}
	nodes := plist.Dict.Nodes
	for i := 0; i < len(nodes); i += 2 {
		if i+1 == len(nodes) || nodes[i].XMLName.Local != "key" {
			return errors.New("invalid plist dictionary")
		}
		key := nodes[i].Value
		if _, ok := fields[key]; ok {
			return errors.New("duplicate plist key")
		}
		if nodes[i+1].XMLName.Local == "string" {
			fields[key] = nodes[i+1].Value
		} else {
			fields[key] = ""
		}
	}
	short, _, _ := strings.Cut(version, "-")
	for k, v := range map[string]string{
		"CFBundleExecutable": "DezirClip", "CFBundleIdentifier": "io.github.qiyuanhuakai.dezirclip.mygo", "CFBundlePackageType": "APPL", "LSMinimumSystemVersion": "13.0",
		"DezirClipCoreVersion": version, "DezirClipSource": source, "CFBundleVersion": short, "CFBundleShortVersionString": short,
	} {
		if fields[k] != v {
			return fmt.Errorf("unexpected bundle key %s", k)
		}
	}
	return nil
}

func checkMachO(b []byte, t artifact.Target, library bool) error {
	if e := artifact.Machine(b, t); e != nil {
		return e
	}
	obj, e := macho.NewFile(bytes.NewReader(b))
	if e != nil {
		return e
	}
	defer obj.Close()
	if library && obj.Type != macho.TypeDylib || !library && obj.Type != macho.TypeExec {
		return errors.New("wrong Mach-O type")
	}
	build, signature := 0, 0
	for _, cmd := range obj.Loads {
		data := cmd.Raw()
		if len(data) < 8 {
			return errors.New("truncated load command")
		}
		switch binary.LittleEndian.Uint32(data) {
		case 0x32: // LC_BUILD_VERSION
			if len(data) < 24 || binary.LittleEndian.Uint32(data[8:]) != 1 || binary.LittleEndian.Uint32(data[12:]) != 13<<16 {
				return errors.New("expected macOS 13.0 deployment target")
			}
			build++
		case 0x1d: // LC_CODE_SIGNATURE. Native validation uses codesign after mount.
			if len(data) < 16 || binary.LittleEndian.Uint32(data[12:]) == 0 || uint64(binary.LittleEndian.Uint32(data[8:]))+uint64(binary.LittleEndian.Uint32(data[12:])) > uint64(len(b)) {
				return errors.New("invalid signature data range")
			}
			signature++
		}
	}
	if build != 1 || signature != 1 {
		return errors.New("missing Mach-O deployment target or signature")
	}
	return nil
}

// VerifyDMG extracts only the app, ignoring the /Applications link. Validate
// in a job independent from the native producer's mounted launch and update.
func VerifyDMG(dmg string, t artifact.Target, version, revision string) error {
	if t.OS != "darwin" || filepath.Base(dmg) != "DezirClip-MyGo_"+version+"_"+t.CPU+".dmg" {
		return errors.New("unexpected DMG name")
	}
	dir, e := os.MkdirTemp("", "dzc-dmg-")
	if e != nil {
		return e
	}
	defer os.RemoveAll(dir)
	abs, e := filepath.Abs(dmg)
	if e != nil {
		return e
	}
	if _, e = run(dir, nil, 2*time.Minute, sevenzip(), "x", "-y", "-o"+dir, abs, "DezirClip/DezirClip.app"); e != nil {
		return e
	}
	files, e := Members(dir)
	if e != nil {
		return e
	}
	const prefix = "DezirClip/DezirClip.app/Contents/"
	const module = "Frameworks/libdzc_native.dylib"
	bin := []string{"MacOS/DezirClip", "Helpers/dzc-darwin-host"}
	if semver.Compare("v"+version, "v0.4.0-0") >= 0 {
		bin = append(bin, "Helpers/dzc")
	}
	if semver.Compare("v"+version, "v0.5.0-0") >= 0 {
		bin = append(bin, module)
	}
	var want []string
	for _, name := range append(slices.Clone(bin), "Info.plist", "Resources/DezirClip.icns", "_CodeSignature/CodeResources") {
		want = append(want, prefix+name)
	}
	slices.Sort(want)
	if !slices.Equal(files, want) {
		return fmt.Errorf("unexpected DMG layout %q", files)
	}
	contents := filepath.Join(dir, prefix)
	b, e := file(filepath.Join(contents, "Info.plist"))
	if e != nil {
		return e
	}
	if e = checkPlist(b, version, revision); e != nil {
		return e
	}
	for _, name := range bin {
		b, e = file(filepath.Join(contents, name))
		if e != nil {
			return e
		}
		if e = checkMachO(b, t, name == module); e != nil {
			return fmt.Errorf("%s: %w", name, e)
		}
		if name == module {
			if e = t.CheckModule(b, version, revision); e != nil {
				return e
			}
		}
		// The Go linker retains the -X string. Rust can inline the CLI's
		// revision in non-contiguous chunks. Its executable build-info
		// is checked after the native builder mounts the signed DMG.
		if name == "MacOS/DezirClip" {
			if e = artifact.CheckRevision(b, revision); e != nil {
				return fmt.Errorf("%s: %w", name, e)
			}
		}
	}
	return nil
}
