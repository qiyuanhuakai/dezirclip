package main

import (
	"errors"
	"path/filepath"
	"runtime"
	"unsafe"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
	"github.com/egoist/mygo"
)

func darwinString(value string) objc.ID {
	// Use explicit byte length for arbitrary UTF-8, including embedded NULs.
	str := objc.ID(objc.GetClass("NSString")).Send(objc.RegisterName("alloc")).Send(
		objc.RegisterName("initWithBytes:length:encoding:"), uintptr(unsafe.Pointer(unsafe.StringData(value))), uintptr(len(value)), uintptr(4))
	runtime.KeepAlive(value)
	return str.Send(objc.RegisterName("autorelease"))
}

// Only present AppKit's chooser. The user selects the service and recipient.
func showDarwinSharePicker(window *mygo.Window, text string, files []string) error {
	invalid := errors.New("SharingUnavailable")
	view := objc.ID(window.NativeHandle()).Send(objc.RegisterName("contentView"))
	if view == 0 {
		return invalid
	}
	objects := objc.ID(objc.GetClass("NSMutableArray")).Send(objc.RegisterName("array"))
	add := objc.RegisterName("addObject:")
	if text != "" {
		str := darwinString(text)
		if str == 0 {
			return invalid
		}
		objects.Send(add, str)
	}
	for _, path := range files {
		if !filepath.IsAbs(path) {
			return invalid
		}
		url := objc.ID(objc.GetClass("NSURL")).Send(objc.RegisterName("fileURLWithPath:"), darwinString(path))
		if url == 0 {
			return invalid
		}
		objects.Send(add, url)
	}
	picker := objc.ID(objc.GetClass("NSSharingServicePicker")).Send(objc.RegisterName("alloc")).Send(objc.RegisterName("initWithItems:"), objects)
	if picker == 0 {
		return invalid
	}
	defer picker.Send(objc.RegisterName("autorelease"))
	type rect struct{ X, Y, W, H float64 }
	var show func(objc.ID, objc.SEL, rect, objc.ID, uintptr)
	fn, err := purego.Dlsym(purego.RTLD_DEFAULT, "objc_msgSend")
	if err != nil {
		return err
	}
	purego.RegisterFunc(&show, fn)
	bounds := objc.Send[rect](view, objc.RegisterName("bounds"))
	anchor := rect{bounds.W * .5, bounds.H * .5, 1, 1}
	show(picker, objc.RegisterName("showRelativeToRect:ofView:preferredEdge:"), anchor, view, 3)
	return nil
}
