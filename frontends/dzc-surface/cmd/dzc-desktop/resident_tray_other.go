//go:build !linux

package main

import "github.com/egoist/mygo"

type toolkitResidentTray struct {
	tray    *mygo.Tray
	icon    []byte
	actions []residentTrayAction
}

func newResidentTray(icon []byte, actions []residentTrayAction) residentTray {
	return &toolkitResidentTray{icon: icon, actions: actions}
}

func (t *toolkitResidentTray) SetVisible(visible bool) error {
	if !visible {
		t.Close()
		return nil
	}
	if t.tray != nil {
		return nil
	}
	tray, err := mygo.NewTray(mygo.TrayOptions{Icon: t.icon, ToolTip: "DezirClip"})
	if err != nil {
		return err
	}
	t.tray = tray
	tray.OnClick(t.actions[0].run)
	items := make([]*mygo.MenuItem, 0, len(t.actions))
	for _, action := range t.actions {
		items = append(items, &mygo.MenuItem{Label: action.label, Click: func(*mygo.MenuItem, *mygo.Window) { action.run() }})
	}
	tray.SetMenu(mygo.NewMenu(items))
	return nil
}

func (t *toolkitResidentTray) SetIcon(icon []byte) error {
	t.icon = icon
	if t.tray != nil {
		return t.tray.SetIcon(icon, false)
	}
	return nil
}

func (t *toolkitResidentTray) Available() bool { return t.tray != nil && trayHostAvailable(t.tray) }

func (t *toolkitResidentTray) Close() {
	if t.tray != nil {
		t.tray.Destroy()
		t.tray = nil
	}
}
