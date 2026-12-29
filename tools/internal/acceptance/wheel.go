package acceptance

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"

	"github.com/MoeForge/moego/json"
	"github.com/qiyuanhuakai/dezirclip/tools/internal/mygo"
)

// Only the virtual input clock changes. A wheel notch can arrive after a
// display wait, six milliseconds later than the frame already in the queue.
func delayedWheel(s *suite) (err error) {
	tmp, err := os.MkdirTemp("", "dzc-wheel-")
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, os.RemoveAll(tmp)) }()
	mod, err := mygo.Prepare(s.root, tmp)
	if err != nil {
		return err
	}
	input := filepath.Join(mod.Patched, "ui", "tester_text.go")
	data, err := os.ReadFile(input)
	if err != nil {
		return err
	}
	send := []byte("t.e.event(platform.SurfaceEvent{Kind: platform.PointerScroll,")
	if bytes.Count(data, send) != 1 {
		return errors.New("review the MyGo Tester clock for this toolkit")
	}
	test := filepath.Join(tmp, "tester_text.go")
	updated := bytes.Replace(data, send, append([]byte("t.h.clock = t.now.Add(refresh + 6_000_000)\n\t"), send...), 1)
	if err = os.WriteFile(test, updated, 0600); err != nil {
		return err
	}
	overlay := filepath.Join(tmp, "overlay.json")
	spec, err := json.Marshal(map[string]map[string]string{"Replace": {input: test}})
	if err != nil {
		return err
	}
	if err = os.WriteFile(overlay, spec, 0600); err != nil {
		return err
	}
	const name = "TestSettingsAboutWheelReversesAtBothEnds"
	cmd := s.command(filepath.Join(s.root, "frontends", "dzc-surface"), append(os.Environ(), "GOWORK=off", "CGO_ENABLED=0"),
		"go", "test", "-v", "-count=1", "-mod=readonly", "-modfile="+mod.Modfile, "-overlay="+overlay, "-run", "^"+name+"$", "./cmd/dzc-desktop")
	var out bytes.Buffer
	cmd.Stdout = io.MultiWriter(os.Stderr, &out)
	cmd.Stderr = os.Stderr
	if err = cmd.Run(); err != nil {
		return err
	}
	if bytes.Count(out.Bytes(), []byte("--- PASS: "+name+" (")) != 1 {
		return errors.New("delayed-frame About wheel test did not pass exactly once")
	}
	return nil
}
