package main

import "github.com/egoist/mygo/ui"

// Only a settings layout transition may transfer editing state. Keep it
// scoped to this visit and this exact control. Privacy text stays in its
// own session-bound controller. Only the caret moves between those fields.
type settingsEditor struct {
	key, section string
	node         ui.Element
	selection    func() (int, int)
	selectText   func(int, int)
	number       *ui.Signal[string]
	retiring     bool
}

type settingsReflow struct {
	key        string
	start, end int
	number     *ui.Signal[string]
}

func (n *nativeMain) beforeSettingsReflow(c *ui.Context, v *nativeSettingsView, previous, next string) {
	if previous == "" {
		return
	}
	v.reflow = nil
	// DynamicOn builds the replacement before disposing the previous
	// controls. Snapshot now, before focus loss can submit a partial number.
	for _, f := range v.editors {
		if !ui.Untrack(f.node.Focused) {
			continue
		}
		f.retiring = true
		n.settingsSection = f.section
		start, end := f.selection()
		anchor := &settingsReflow{f.key, start, end, f.number}
		v.reflow = anchor
		c.Post(func() {
			if v.reflow == anchor {
				v.reflow = nil
			}
		})
		break
	}
	if previous == "rail" && next != "rail" {
		// Only transfer the active section on a real resize. Opening a
		// fresh accordion must leave previously closed sections closed.
		if n.settingsOpen == nil {
			n.settingsOpen = map[string]*ui.Signal[bool]{}
		}
		n.settingsOpen[n.settingsSection] = ui.NewSignal(true)
	}
}

func (v *nativeSettingsView) bindEditor(c *ui.Context, f *settingsEditor) {
	if v == nil {
		return
	}
	if v.editors == nil {
		v.editors = make(map[string]*settingsEditor)
	}
	v.editors[f.key] = f
	ui.OnCleanup(func() {
		if v.editors[f.key] == f {
			delete(v.editors, f.key)
		}
	})
	a := v.reflow
	if a == nil || a.key != f.key {
		return
	}
	v.reflow = nil
	current := func() bool { return v.editors[f.key] == f && !f.retiring }
	c.Post(func() {
		if !current() {
			return
		}
		f.node.Focus()
		// Commit fields select the whole value on first focus. Resume
		// the original selection after that normal focus handler runs.
		c.Post(func() {
			if current() && f.node.Focused() {
				f.selectText(a.start, a.end)
			}
		})
	})
}
