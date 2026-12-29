package acceptance

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/MoeForge/moego/json"
	"github.com/qiyuanhuakai/dezirclip/tools/internal/mygo"
)

// Compile the placement and focus probes in the toolkit's internal package.
// An overlay keeps both the upstream cache and the candidate copy immutable.
func gtkPatch(s *suite) (err error) {
	tmp, err := os.MkdirTemp("", "dzc-gtk-")
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, os.RemoveAll(tmp)) }()
	mod, err := mygo.Prepare(s.root, tmp)
	if err != nil {
		return err
	}
	before, err := mod.Snapshot()
	if err != nil {
		return err
	}
	defer func() {
		after, e := mod.Snapshot()
		err = errors.Join(err, e)
		if after != before {
			err = errors.Join(err, errors.New("GTK regression tests changed toolkit inputs"))
		}
	}()
	spec, err := json.Marshal(map[string]map[string]string{"Replace": {filepath.Join(mod.Patched, "internal/linux/dzc_regression_test.go"): filepath.Join(s.root, "scripts/tests/fixtures/mygo-linux/placement_focus_test.go")}})
	if err != nil {
		return err
	}
	overlay := filepath.Join(tmp, "overlay.json")
	if err = os.WriteFile(overlay, spec, 0600); err != nil {
		return err
	}
	cmd := s.command(mod.Patched, append(os.Environ(), "GOWORK=off", "CGO_ENABLED=0"), "go", "test", "-mod=readonly", "-v", "-count=1", "-run", "^TestDezirClip", "-tags=mygo_noinspector,mygo_nodownload", "-overlay="+overlay, "./internal/linux")
	var out bytes.Buffer
	cmd.Stdout = io.MultiWriter(os.Stderr, &out)
	cmd.Stderr = os.Stderr
	if err = cmd.Run(); err != nil {
		return err
	}
	for _, test := range []string{"TestDezirClipLayerRoundTrip", "TestDezirClipPopoverFocus"} {
		if bytes.Count(out.Bytes(), []byte("--- PASS: "+test+" (")) != 1 {
			return fmt.Errorf("expected exactly one pass of %s", test)
		}
	}
	return nil
}
