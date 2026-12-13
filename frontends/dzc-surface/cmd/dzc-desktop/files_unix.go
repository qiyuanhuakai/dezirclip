//go:build darwin || linux

package main

import (
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/transfer"
)

func startFileDrag(window *mygo.Window, paths []string, done func(error)) {
	data, err := transfer.FileData(paths...)
	if err != nil {
		done(err)
		return
	}
	// MyGo ties this copy-only offer to the current primary pointer gesture
	// and retains the URI data until the destination or cancellation ends it.
	if err := window.StartDataDrag(data, mygo.DragOptions{
		Operations: transfer.Copy,
		Done:       func(result transfer.Result) { done(result.Err) },
	}); err != nil {
		done(err)
	}
}
