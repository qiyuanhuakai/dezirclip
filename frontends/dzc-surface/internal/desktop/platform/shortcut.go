package platform

import (
	"maps"
	"strings"
	"unicode"

	"github.com/egoist/mygo"
)

// MyGo only confirms portal assignments after RegisterWith returns. Keep
// those replies in the resident, even while the settings renderer is gone.
// Registration, callbacks and the listener all run on the UI thread.
var desktopKeys = make(map[string]string)
var publishKeys func(map[string]string)

func WatchShortcutBindings(publish func(map[string]string)) { publishKeys = publish }

func PublishShortcutBindings() {
	if publishKeys != nil {
		publishKeys(maps.Clone(desktopKeys))
	}
}

func RegisterShortcut(key string, pressed func()) error {
	if !NativeWayland() {
		return mygo.GlobalShortcut.Register(key, pressed)
	}
	err := mygo.GlobalShortcut.RegisterWith(key, mygo.GlobalShortcutOptions{
		OnKeys: func(actual string) {
			if _, active := desktopKeys[key]; !active {
				return
			}
			label := []rune(strings.TrimSpace(strings.Map(func(r rune) rune {
				if unicode.IsControl(r) {
					return -1
				}
				return r
			}, actual)))
			value := string(label[:min(len(label), 100)])
			if desktopKeys[key] != value {
				desktopKeys[key] = value
				PublishShortcutBindings()
			}
		},
	}, pressed)
	if err == nil {
		desktopKeys[key] = ""
		PublishShortcutBindings()
	}
	return err
}

func UnregisterShortcut(key string) {
	mygo.GlobalShortcut.Unregister(key)
	if _, ok := desktopKeys[key]; ok {
		delete(desktopKeys, key)
		PublishShortcutBindings()
	}
}
