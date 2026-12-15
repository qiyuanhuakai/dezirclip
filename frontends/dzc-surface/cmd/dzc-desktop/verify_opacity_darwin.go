package main

import (
	"fmt"

	"github.com/ebitengine/purego/objc"
	"github.com/egoist/mygo"
)

type appKitRect struct{ X, Y, W, H float64 }

// Look up the toolbar in our own AppKit accessibility tree. This requires
// neither a global input tap nor permission to control other applications.
func opacitySlider(child, role objc.ID) objc.ID {
	if child == 0 {
		return 0
	}
	if name := child.Send(objc.RegisterName("accessibilityRole")); name != 0 &&
		objc.Send[bool](name, objc.RegisterName("isEqualToString:"), role) {
		return child
	}
	children := child.Send(objc.RegisterName("accessibilityChildren"))
	for i, count := uintptr(0), uintptr(children.Send(objc.RegisterName("count"))); i < count; i++ {
		if slider := opacitySlider(children.Send(objc.RegisterName("objectAtIndex:"), i), role); slider != 0 {
			return slider
		}
	}
	return 0
}

func verifyOpacityDrag(label string, wait func(string, func() bool) error, current func() *previewOpacityControl) error {
	var control *previewOpacityControl
	var track appKitRect
	if err := wait(label+" opacity slider bounds", func() bool {
		control = current()
		if control == nil || control.window == nil || !control.window.IsVisible() {
			return false
		}
		win := objc.ID(control.window.NativeHandle())
		view := findView(win.Send(objc.RegisterName("contentView")), objc.GetClass("MyGoSurfaceView"))
		slider := opacitySlider(view, darwinString("AXSlider"))
		if slider == 0 {
			return false
		}
		track = objc.Send[appKitRect](slider, objc.RegisterName("accessibilityFrame"))
		frame := objc.Send[appKitRect](win, objc.RegisterName("frame"))
		track.X, track.Y = track.X-frame.X, track.Y-frame.Y
		return track.W > 0 && track.H > 0 && track.X >= 0 && track.Y >= 0
	}); err != nil {
		return err
	}
	// Separate turns and two direction changes catch a remount after the
	// initial press. A click or a final-value-only assertion misses it.
	for _, step := range []struct {
		kind     uint
		x        float64
		min, max int
	}{{1, .2, 0, 27}, {6, .8, 73, 100}, {6, .35, 14, 42}, {6, .72, 66, 95}, {2, .72, 66, 95}} {
		var dispatchErr error
		mygo.RunOnMain(func() {
			if current() != control || control.window.IsDestroyed() || !control.window.IsVisible() {
				dispatchErr = fmt.Errorf("%s preview closed during drag", label)
				return
			}
			point := appKitPoint{track.X + track.W*step.x, track.Y + track.H/2}
			dispatchErr = appKitMouse(objc.ID(control.window.NativeHandle()), point, 0, false, step.kind)
		})
		if dispatchErr != nil {
			return dispatchErr
		}
		var value int
		if err := wait(fmt.Sprintf("%s opacity event %d at %.2f", label, step.kind, step.x), func() bool {
			value = control.value
			return current() == control && value >= step.min && value <= step.max &&
				(step.kind != 2 || !control.writing && control.committed == value && !control.failed)
		}); err != nil {
			return fmt.Errorf("%w (value %d, track %+v)", err, value, track)
		}
	}
	return nil
}
