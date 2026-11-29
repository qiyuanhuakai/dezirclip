package main

import _ "embed"

//go:embed tray-privacy.png
var privacyTrayIcon []byte

type residentTray interface {
	SetVisible(bool) error
	SetIcon([]byte) error
	Available() bool
	Close()
}

type residentTrayAction struct {
	label string
	run   func()
}
