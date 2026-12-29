package acceptance

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const privateRow = "fixture-private-only-20261120"

func (n *nativeSession) protect() error {
	if e := n.chord(controlKey, shiftKey, f8Key); e != nil {
		return e
	}
	if _, e := n.row(mainTitle, decoy); e != nil {
		return e
	}
	w := n.viewable(mainTitle)
	if e := n.focus(w); e != nil {
		return e
	}
	secret, e := n.offer("UTF8_STRING", []byte(privateRow))
	if e != nil {
		return e
	}
	defer secret.stop()
	disclosed := func() bool {
		f, ok := n.frame(mainTitle)
		if !ok {
			return false
		}
		_, ok = n.find(f, func(t node) bool {
			if strings.Contains(t.name, privateRow) {
				return true
			}
			value, has := n.edit(t)
			return has && strings.Contains(value, privateRow)
		})
		return ok
	}
	concealed := func() error {
		return n.wait("protected item concealed", func() bool {
			return n.has("Reveal sensitive entry") && n.has("Sensitive content hidden") && !disclosed()
		})
	}
	reveal := func() error {
		if e := n.press("Reveal sensitive entry"); e != nil {
			return e
		}
		return n.wait("explicit reveal", disclosed)
	}
	if e = concealed(); e != nil {
		return e
	}
	// Check physical synthetic DB, journal and attachments as well as the
	// public projection. Never print protected bytes even on failure.
	check := func() error {
		dir := filepath.Dir(n.c.p.db)
		if e := filepath.WalkDir(dir, func(path string, item os.DirEntry, err error) error {
			if err != nil || !item.Type().IsRegular() {
				return err
			}
			b, e := os.ReadFile(path)
			if os.IsNotExist(e) {
				return nil
			}
			if e != nil {
				return e
			}
			if bytes.Contains(b, []byte(privateRow)) {
				return errors.New("protected plaintext persisted in synthetic profile")
			}
			return nil
		}); e != nil {
			return e
		}
		if strings.Contains(n.c.call("list", "8", "--json"), privateRow) {
			return errors.New("protected payload visible to CLI")
		}
		return n.c.first
	}
	if e = check(); e != nil {
		return e
	}
	if e = reveal(); e != nil {
		return e
	}
	if e = n.press("Hide sensitive entry"); e != nil {
		return e
	}
	if e = concealed(); e != nil {
		return e
	}
	if e = reveal(); e != nil {
		return e
	}
	other, e := n.editorTarget("editor1", "40")
	if e != nil {
		return e
	}
	defer other.stop()
	if e = concealed(); e != nil {
		return e
	}
	if e = n.chord(controlKey, shiftKey, f8Key); e != nil {
		return e
	}
	if e = n.wait("focus returns to history", func() bool { return n.active() == w }); e != nil {
		return e
	}
	if disclosed() {
		return errors.New("refocus re-exposed protected content")
	}
	const public = "fixture-safe-clipboard-marker"
	external, e := n.offer("UTF8_STRING", []byte(public))
	if e != nil {
		return e
	}
	defer external.stop()
	if _, e = n.row(mainTitle, public); e != nil {
		return e
	}
	for i := 0; i < 2; i++ {
		if e = n.chord(downKey); e != nil {
			return e
		}
		time.Sleep(90 * time.Millisecond)
	}
	if e = n.chord(controlKey, 'c'); e != nil {
		return e
	}
	if e = n.visible(mainTitle, "Reveal the sensitive entry first"); e != nil {
		return e
	}
	if string(n.selection("UTF8_STRING")) != public {
		return errors.New("concealed copy changed clipboard")
	}
	if e = reveal(); e != nil {
		return e
	}
	if e = n.chord(controlKey, 'c'); e != nil {
		return e
	}
	if e = n.wait("authorized copy", func() bool { return string(n.selection("UTF8_STRING")) == privateRow }); e != nil {
		return e
	}
	if n.has("Reveal sensitive entry") {
		if e = reveal(); e != nil {
			return e
		}
	}
	if e = n.press("Settings"); e != nil {
		return e
	}
	if e = n.visible(mainTitle, "Launch at Startup"); e != nil {
		return e
	}
	if disclosed() {
		return errors.New("settings retained protected content")
	}
	if e = n.press("Close", "Back"); e != nil {
		return e
	}
	if e = concealed(); e != nil {
		return e
	}
	return check()
}
