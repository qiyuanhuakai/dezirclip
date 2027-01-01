// Command dzc-dev is a repository-only development tool.
package main

import (
	"errors"
	"flag"
	"fmt"
	"github.com/MoeForge/moego/json"
	"os"
	"path/filepath"

	"github.com/qiyuanhuakai/dezirclip/tools/internal/acceptance"
	"github.com/qiyuanhuakai/dezirclip/tools/internal/appimage"
	"github.com/qiyuanhuakai/dezirclip/tools/internal/build"
	"github.com/qiyuanhuakai/dezirclip/tools/internal/bundle"
	"github.com/qiyuanhuakai/dezirclip/tools/internal/ci"
	"github.com/qiyuanhuakai/dezirclip/tools/internal/generate"
	"github.com/qiyuanhuakai/dezirclip/tools/internal/guard"
	"github.com/qiyuanhuakai/dezirclip/tools/internal/mygo"
	"github.com/qiyuanhuakai/dezirclip/tools/internal/release"
	"github.com/qiyuanhuakai/dezirclip/tools/internal/signing"
	"github.com/qiyuanhuakai/dezirclip/tools/internal/standalone"
	"github.com/qiyuanhuakai/dezirclip/tools/internal/version"
	"github.com/qiyuanhuakai/dezirclip/tools/internal/winicon"
)

const usage = `dzc-dev [--root DIR] COMMAND
  ci plan | check
  guard install DIR | check DIR | audit | run COMMAND [ARGS...]
  version check [vX.Y.Z]    verify workspace, release pins, issue policy and optional tag notes
  version set vX.Y.Z        stage and apply a forward release bump
  generate --check   verify all generated groups
  generate protocol|i18n|emoji|themes [--check]   generate or verify one group
  generate emoji --artwork DIR [--check]   rebuild the atlas from Twemoji assets/72x72
  generate themes --refresh [--check]   use the cached pinned modules
  generate themes --native-source DIR --presets-source DIR [--check]
  mygo prepare DIR          prepare an isolated, verified replacement module
  windows-icon ARCH FILE    write the desktop COFF resource (amd64 or arm64)
  build [--target TRIPLE] [--debug] [--helpers-only|--use-helpers]
  test unit|desktop|integration [--list] [--scenario NAME,...] [--platform OS] [--desktop-dir DIR] [--report FILE]
  package desktop --target TRIPLE --revision SHA [--tag TAG] [--from DIR] [--stage DIR] [--out DIR] [--nsis-zip FILE]
  package --target TRIPLE [--binary FILE] [--out DIR] [--revision SHA]
  appimage sdk --target linux-ARCH --out NEW_DIR [--source SIGNED_SNAPSHOT_DIR]
  release plan [--tag TAG] [--revision SHA]
  release baselines [--tag TAG]    list upgrade inputs for this checkout or a future tag
  release baselines --target TARGET --dir PARENT
  release baseline --tag TAG --target TARGET --dir NEW_DIR
  release check-clients
  release verify --dir PACKAGES --revision SHA
  release test-packages --dir PACKAGES --target TARGET --rehearsal --public-key FILE
  release rehearse [--run-id ID --attempt N]
  release verify-published-seal --tag TAG --run-id ID --attempt N
  release sign [--rehearsal-public-key FILE] ARTIFACT...
  release verify-clients --version VERSION [--public-key FILE] ARTIFACT...
  release verify-signatures [--version VERSION] [--public-key FILE] ARTIFACT...
  verify package FILE [--static-only] [--revision SHA]
  theme preview SOURCE NEW_DIR   render light and dark offline fixtures
`

func repository(dir string, explicit bool) (string, error) {
	root, err := filepath.Abs(dir)
	if err != nil {
		return "", err
	}
	for {
		if _, err := os.Stat(filepath.Join(root, "Cargo.toml")); err == nil {
			if _, err := os.Stat(filepath.Join(root, "packaging", "desktop.json")); err == nil {
				return root, nil
			}
		}
		if explicit || filepath.Dir(root) == root {
			return "", fmt.Errorf("DezirClip workspace not found at %s", dir)
		}
		root = filepath.Dir(root)
	}
}

func run(args []string) error {
	// A package-only sandbox has no checkout. It may guard a child process,
	// but must not silently skip a source audit.
	if len(args) > 1 && args[0] == "guard" && args[1] == "run" {
		return guard.Command("", args[1:])
	}
	if len(args) == 2 && args[0] == "package-sandbox" {
		return acceptance.PackageChild(args[1])
	}
	if len(args) == 3 && args[0] == "release" && args[1] == "rehearse-interruption" {
		return release.RehearsalChild(args[2])
	}
	dir := "."
	explicit := len(args) > 0 && args[0] == "--root"
	if explicit {
		if len(args) < 2 || args[1] == "" {
			return errors.New("--root needs a directory")
		}
		dir, args = args[1], args[2:]
	}
	if len(args) == 0 || len(args) == 1 && (args[0] == "--help" || args[0] == "help") {
		fmt.Print(usage)
		return nil
	}
	root, err := repository(dir, explicit)
	if err != nil {
		return err
	}
	switch args[0] {
	case "ci":
		return ci.Command(root, args[1:])
	case "guard":
		return guard.Command(root, args[1:])
	case "test":
		return acceptance.Command(root, args[1:])
	case "appimage":
		if len(args) < 2 || args[1] != "sdk" {
			return errors.New(usage)
		}
		return appimage.SDK(root, args[2:])
	case "release":
		if len(args) >= 2 && args[1] == "verify-clients" {
			return signing.VerifyClients(root, args[2:])
		}
		if len(args) < 2 || args[1] != "sign" && args[1] != "verify-signatures" {
			return release.Command(root, args[1:])
		}
		return signing.Command(root, args[2:], args[1] == "verify-signatures")
	case "package":
		if len(args) > 1 && args[1] == "desktop" {
			return bundle.Command(root, args[2:])
		}
		return standalone.Command(root, args[1:], false)
	case "verify":
		if len(args) < 2 || args[1] != "package" {
			return errors.New(usage)
		}
		return standalone.Command(root, args[2:], true)
	case "theme":
		if len(args) != 4 || args[1] != "preview" || args[2] == "" || args[3] == "" {
			return errors.New(usage)
		}
		names, err := build.Preview(root, args[2], args[3])
		if err != nil {
			return err
		}
		return json.NewEncoder(os.Stdout).Encode(map[string]any{"output": args[3], "files": names})
	case "build":
		var opts build.Options
		fs := flag.NewFlagSet("build", flag.ContinueOnError)
		fs.StringVar(&opts.Target, "target", "", "Rust target triple (default host)")
		fs.BoolVar(&opts.Debug, "debug", false, "use Cargo debug profile")
		fs.BoolVar(&opts.UseHelpers, "use-helpers", false, "bind the verified Linux SDK binaries")
		fs.BoolVar(&opts.HelpersOnly, "helpers-only", false, "build Rust companions only")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		if fs.NArg() != 0 {
			return errors.New(usage)
		}
		result, err := build.Run(root, opts)
		if err != nil {
			return err
		}
		return json.NewEncoder(os.Stdout).Encode(result)
	case "windows-icon":
		if len(args) != 3 {
			return errors.New(usage)
		}
		if err := winicon.Write(root, args[1], args[2]); err != nil {
			return err
		}
		return json.NewEncoder(os.Stdout).Encode(map[string]string{"arch": args[1], "resource": args[2]})
	case "mygo":
		if len(args) != 3 || args[1] != "prepare" || args[2] == "" {
			return errors.New(usage)
		}
		result, err := mygo.Prepare(root, args[2])
		if err != nil {
			return err
		}
		return json.NewEncoder(os.Stdout).Encode(result)
	case "generate":
		var opts generate.Options
		name := ""
		for i := 1; i < len(args); i++ {
			arg := args[i]
			switch {
			case arg == "--refresh" && !opts.Refresh:
				opts.Refresh = true
			case (arg == "--artwork" || arg == "--native-source" || arg == "--presets-source") && i+1 < len(args):
				i++
				if args[i] == "" || args[i][0] == '-' {
					return errors.New(usage)
				}
				if arg == "--artwork" && opts.Artwork == "" {
					opts.Artwork = args[i]
				} else if arg == "--native-source" && opts.Native == "" {
					opts.Native = args[i]
				} else if arg == "--presets-source" && opts.Presets == "" {
					opts.Presets = args[i]
				} else {
					return errors.New(usage)
				}
			case arg == "--check" && !opts.Check:
				opts.Check = true
			case name == "" && arg != "" && arg[0] != '-':
				name = arg
			default:
				return errors.New(usage)
			}
		}
		if name == "" && !opts.Check || name != "emoji" && opts.Artwork != "" || name != "themes" && (opts.Refresh || opts.Native != "" || opts.Presets != "") {
			return errors.New(usage)
		}
		count, err := generate.Run(root, name, opts)
		if err != nil {
			return err
		}
		return json.NewEncoder(os.Stdout).Encode(map[string]any{"check": opts.Check, "files": count, "generator": name})
	case "version":
		if len(args) < 2 || len(args) > 3 || args[1] != "check" && args[1] != "set" || args[1] == "set" && len(args) != 3 {
			return errors.New(usage)
		}
		tag := ""
		if len(args) == 3 {
			tag = args[2]
			if tag == "" {
				return errors.New("empty release tag")
			}
		}
		result, err := version.Run(root, tag, args[1] == "set")
		if err != nil {
			return err
		}
		if args[1] == "check" {
			if err := version.CheckMaintenance(root, result.Version); err != nil {
				return err
			}
		}
		return json.NewEncoder(os.Stdout).Encode(result)
	default:
		return errors.New(usage)
	}
}

func main() {
	if guard.Trap() {
		os.Exit(125)
	}
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
