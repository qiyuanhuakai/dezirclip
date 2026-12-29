package acceptance

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

func preview(s *suite) (err error) {
	desktop := s.binary("dzc-desktop")
	if err = require(desktop); err != nil {
		return err
	}
	p, err := scratch()
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, p.close()) }()
	if err = s.invoke(p.dir, p.env, desktop, "--native-tools-check"); err != nil {
		return err
	}
	source := filepath.Join(s.root, "skills", "dezirclip-theme", "assets", "forest.theme.json")
	for _, mode := range []string{"module", "fallback"} {
		env := p.env
		if mode == "fallback" {
			env = append(env, "MYGO_NATIVE_DZC_NATIVE="+filepath.Join(p.dir, "not-allowed"))
			if cmdErr := s.command(p.dir, env, desktop, "--native-tools-check").Run(); cmdErr == nil {
				return errors.New("accepted external module override")
			}
		}
		if err = s.invoke(p.dir, env, desktop, "--theme-preview", "--source", source, "--output", filepath.Join(p.dir, mode),
			"--mode", "both", "--scene", "all", "--time-ms", "0"); err != nil {
			return err
		}
	}
	n := 0
	dir := filepath.Join(p.dir, "module")
	err = filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if filepath.Ext(path) != ".png" {
			return nil
		}
		rel, err := filepath.Rel(dir, path)
		if err != nil {
			return err
		}
		a, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		b, err := os.ReadFile(filepath.Join(p.dir, "fallback", rel))
		if err != nil {
			return err
		}
		if len(a) == 0 || !bytes.Equal(a, b) {
			return fmt.Errorf("preview differs for %s", rel)
		}
		n++
		return nil
	})
	if err == nil && n != 20 {
		return fmt.Errorf("expected both modes of each scene, got %d files", n)
	}
	return err
}
