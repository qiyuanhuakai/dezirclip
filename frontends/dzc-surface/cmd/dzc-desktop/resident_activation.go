package main

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"log"
	"os"
	"sync"
	"time"

	"github.com/egoist/mygo"
	"github.com/godbus/dbus/v5"
	"github.com/qiyuanhuakai/dezirclip/clients/go/client"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/internal/desktop/platform"
)

const residentInterface = "io.github.qiyuanhuakai.DezirClip.MyGo"
const residentPath dbus.ObjectPath = "/io/github/qiyuanhuakai/DezirClip/MyGo"
const quickPasteActivation = "quick-paste"
const sequentialPasteActivation = "paste-next"
const togglePrivacyActivation = "toggle-privacy"
const screenshotActivation = "screenshot"
const regionScreenshotActivation = "screenshot-region"

func desktopActivation(args []string) string {
	if len(args) == 1 {
		switch args[0] {
		case "--show":
			return "show"
		case "--settings":
			return "settings"
		case "--search":
			return "search"
		case "--" + quickPasteActivation:
			return quickPasteActivation
		case "--" + sequentialPasteActivation:
			return sequentialPasteActivation
		case "--" + togglePrivacyActivation:
			return togglePrivacyActivation
		case "--" + screenshotActivation:
			return screenshotActivation
		case "--" + regionScreenshotActivation:
			return regionScreenshotActivation
		}
	}
	return ""
}

// A private session-bus connection owns the name for as long as this resident
// is serving a profile. The renderer never takes ownership.
func setupResidentActivation(owner *client.Client, minimized bool, activation string, present func(string)) (release func(), forwarded bool, err error) {
	if !platform.NativeWayland() {
		return func() {}, false, nil
	}
	database, err := owner.DesktopDatabase()
	if err != nil {
		return nil, false, err
	}
	bus, err := dbus.ConnectSessionBus()
	if err != nil {
		log.Printf("Desktop launcher forwarding unavailable: %v", err)
		return func() {}, false, nil
	}
	closeBus := sync.OnceFunc(func() { _ = bus.Close() })
	defer func() {
		if release == nil {
			closeBus()
		}
	}()
	// Separate profiles can run side by side. Use the Host's canonical
	// database path so symlinked launches and Host restarts share ownership.
	key := sha256.Sum256([]byte(database + "\x00" + os.Getenv("WAYLAND_DISPLAY")))
	name := fmt.Sprintf("%s.p%x", residentInterface, key[:16])
	err = bus.ExportMethodTable(map[string]any{"Present": func(command string) *dbus.Error {
		switch command {
		case "show", "settings", "search", quickPasteActivation, sequentialPasteActivation, togglePrivacyActivation,
			screenshotActivation, regionScreenshotActivation:
			mygo.App.WhenReady(func() { present(command) })
			return nil
		default:
			return dbus.NewError("org.freedesktop.DBus.Error.InvalidArgs", []any{"unknown desktop command"})
		}
	}}, residentPath, residentInterface)
	if err != nil {
		return nil, false, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	for range 2 {
		var result uint32
		err = bus.BusObject().CallWithContext(ctx, "org.freedesktop.DBus.RequestName", 0, name, uint32(dbus.NameFlagDoNotQueue)).Store(&result)
		if err != nil {
			return nil, false, err
		}
		if dbus.RequestNameReply(result) == dbus.RequestNameReplyPrimaryOwner {
			return closeBus, false, nil
		}
		if minimized {
			return nil, true, nil
		}
		if activation == "" {
			activation = "show"
		}
		err = bus.Object(name, residentPath).CallWithContext(ctx, residentInterface+".Present", dbus.FlagNoAutoStart, activation).Err
		var busError dbus.Error
		if errors.As(err, &busError) && (busError.Name == "org.freedesktop.DBus.Error.NameHasNoOwner" ||
			busError.Name == "org.freedesktop.DBus.Error.ServiceUnknown") {
			// The owner exited between RequestName and the call. Try to
			// acquire the name once more before reporting failure.
			continue
		}
		return nil, err == nil, err
	}
	return nil, false, err
}
