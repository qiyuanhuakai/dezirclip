package acceptance

import (
	"errors"
	"fmt"
	"github.com/MoeForge/moego/json"
	"time"
)

func (v *waylandView) privacy() error {
	c := v.c
	var toggles []bool
	check := func(enabled, hidden bool) error {
		toggles = append(toggles, enabled)
		want, err := json.Marshal([]any{enabled, toggles})
		if err != nil {
			return err
		}
		if e := v.wait(fmt.Sprintf("privacy transition %d", len(toggles)), func() bool {
			return c.db("privacy") == string(want)
		}); e != nil {
			return e
		}
		if hidden && (len(v.mapped()) != 0 || v.has(decoy)) {
			return errors.New("privacy shortcut unexpectedly revealed history")
		}
		return nil
	}
	if e := check(true, true); e != nil {
		return e
	}
	if e := v.launch("--toggle-privacy"); e != nil {
		return e
	}
	if e := check(false, true); e != nil {
		return e
	}
	if !v.setting("privacy_session_hotkey", "Ctrl+Alt+P") {
		return errors.New("configured shortcut lost")
	}
	for _, next := range []bool{true, false} {
		if e := v.activate("ctrl+alt+p"); e != nil {
			return e
		}
		if e := check(next, true); e != nil {
			return e
		}
	}
	keyboard, e := c.s.start(c.p.dir, c.p.env, "/fixture/wtype", "-s", "120000")
	if e != nil {
		return e
	}
	defer keyboard.stop()
	if e = v.launch("--settings"); e != nil {
		return e
	}
	if e = v.press("Privacy"); e != nil {
		return e
	}
	if e = v.press("Toggle privacy session shortcut"); e != nil {
		return e
	}
	if e = v.wait("active privacy recorder", func() bool {
		n, ok := v.controlNamed("Enter shortcut manually")
		return ok && v.state(n.ref)&sensitive != 0
	}); e != nil {
		return e
	}
	if e = v.keys("-s", "120", "-M", "ctrl", "-M", "alt", "-k", "F11", "-m", "alt", "-m", "ctrl"); e != nil {
		return e
	}
	if e = v.wait("saved privacy recorder", func() bool { return v.setting("privacy_session_hotkey", "Ctrl+Alt+F11") }); e != nil {
		return e
	}
	if e = v.binding("ctrl+alt+f11", true); e != nil {
		return e
	}
	if e = v.binding("ctrl+alt+p", false); e != nil {
		return e
	}
	if e = v.activate("ctrl+alt+f11"); e != nil {
		return e
	}
	if e = check(true, false); e != nil {
		return e
	}
	time.Sleep(300 * time.Millisecond)
	if e = v.press("Setting help: Toggle privacy session shortcut"); e != nil {
		return e
	}
	if e = v.press("Clear shortcut", "CLEAR SHORTCUT"); e != nil {
		return e
	}
	if e = v.wait("cleared preference in visible privacy panel", func() bool {
		return v.setting("privacy_session_hotkey", "") && !v.single().Empty() && v.has("Privacy session")
	}); e != nil {
		return e
	}
	return v.binding("ctrl+alt+f11", false)
}
