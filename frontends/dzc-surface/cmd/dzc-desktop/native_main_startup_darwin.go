package main

import (
	"context"
	"errors"

	"github.com/ebitengine/purego/objc"
	"github.com/qiyuanhuakai/dezirclip/clients/go/client"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/internal/buildinfo"
)

func launchDarwinProfile(ctx context.Context, root string, interactive bool) (*client.Client, func(), error) {
	owner, stop, err := client.LaunchBundledDesktop(ctx, buildinfo.Version, root)
	if err != nil && interactive {
		initializeSystemLanguage()
		language := mainLanguage("system")
		if errors.Is(err, client.ErrProfileKeyUnavailable) {
			if !startupAlert(language.text("mac_key_access"), language.text("mac_key_retry"), language.text("mac_key_cancel")) {
				return nil, nil, err
			}
			owner, stop, err = client.AuthorizeBundledDesktop(ctx, buildinfo.Version, root)
		}
		if err != nil {
			message := language.text("mac_start_failed")
			if errors.Is(err, client.ErrProfileKeyUnavailable) {
				message = language.text("mac_key_failed")
			}
			startupAlert(message, language.text("mac_key_cancel"), "")
		}
	}
	return owner, stop, err
}

// The window toolkit has not entered its event loop yet. Use AppKit's modal
// loop on the main thread, without revealing profile paths or clipboard data.
func startupAlert(message, primary, cancel string) bool {
	pool := objc.ID(objc.GetClass("NSAutoreleasePool")).Send(objc.RegisterName("new"))
	defer pool.Send(objc.RegisterName("drain"))
	app := objc.ID(objc.GetClass("NSApplication")).Send(objc.RegisterName("sharedApplication"))
	app.Send(objc.RegisterName("activateIgnoringOtherApps:"), true)
	alert := objc.ID(objc.GetClass("NSAlert")).Send(objc.RegisterName("new"))
	defer alert.Send(objc.RegisterName("release"))
	alert.Send(objc.RegisterName("setMessageText:"), darwinString("DezirClip"))
	alert.Send(objc.RegisterName("setInformativeText:"), darwinString(message))
	alert.Send(objc.RegisterName("addButtonWithTitle:"), darwinString(primary))
	if cancel != "" {
		alert.Send(objc.RegisterName("addButtonWithTitle:"), darwinString(cancel))
	}
	return objc.Send[int64](alert, objc.RegisterName("runModal")) == 1000
}
