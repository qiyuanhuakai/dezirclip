package standalone

import (
	"errors"
	"flag"
	"fmt"
	"path/filepath"

	"github.com/qiyuanhuakai/dezirclip/tools/internal/artifact"
	"github.com/qiyuanhuakai/dezirclip/tools/internal/version"
)

// Command writes just the absolute path on success, for use by local shells and CI.
func Command(root string, args []string, verify bool) error {
	var target, binary, dir, archive, revision string
	var static, buildOnly, containers bool
	flags := flag.NewFlagSet("package", flag.ContinueOnError)
	flags.StringVar(&revision, "revision", "", "require a full source commit")
	if verify {
		if len(args) == 0 {
			return errors.New("missing CLI archive")
		}
		archive, args = args[0], args[1:]
		flags.BoolVar(&static, "static-only", false, "inspect a foreign-architecture binary without executing")
		flags.BoolVar(&containers, "linux-runtime", false, "also verify in clean Linux containers")
	} else {
		flags.StringVar(&target, "target", "", "Rust target triple")
		flags.StringVar(&binary, "binary", "", "use a previously built CLI")
		flags.StringVar(&dir, "out", filepath.Join(root, "artifacts", "standalone"), "output directory")
		flags.BoolVar(&buildOnly, "package-only", false, "skip development tests in the standalone build")
	}
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 0 || static && containers || revision != "" && !artifact.IsRevision(revision) {
		return errors.New("invalid package options")
	}
	v, err := version.Run(root, "", false)
	if err != nil {
		return err
	}
	if verify {
		archive, err = filepath.Abs(archive)
		if err != nil {
			return err
		}
		if err := Verify(root, v.Version, archive, revision, static); err != nil {
			return err
		}
		if containers {
			if err := runtimeMatrix(root, archive, revision); err != nil {
				return err
			}
		}
	} else {
		t, err := artifact.Parse(target)
		if err != nil || t.OS == "darwin" {
			return fmt.Errorf("unsupported standalone target %q", target)
		}
		if binary == "" {
			binary, err = build(root, t, buildOnly)
			if err != nil {
				return err
			}
		}
		dir, err = filepath.Abs(dir)
		if err != nil {
			return err
		}
		archive, err = Package(root, v.Version, binary, dir, revision, t)
		if err != nil {
			return err
		}
	}
	fmt.Println(archive)
	return nil
}
