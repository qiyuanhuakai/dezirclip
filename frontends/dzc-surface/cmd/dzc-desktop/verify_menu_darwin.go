package main

import (
	"context"
	"fmt"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
	"github.com/egoist/mygo"
	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
)

func verifyMenuBar(ctx context.Context, desktop *darwinDesktop, state protocol.RuntimeState, wait func(string, func() bool) error) error {
	n := desktop.nativeMain
	var menu menuObservation
	var err error
	mygo.RunOnMain(func() { err = menu.start() })
	if err != nil {
		return err
	}
	defer mygo.RunOnMain(menu.stop)
	// AppKit can publish a nonempty status window while its replacement
	// button is still being laid out. Require a stable, hit-tested target
	// across two main-loop turns. Never retry a dispatched action.
	click := func(down, flags uint) error {
		var clickErr error
		var previous statusClickTarget
		if err := wait("menu button accepts clicks", func() bool {
			target := menuClickTarget()
			stable := target == previous
			previous = target
			if !stable || target.window == 0 || desktop.tray == nil {
				return false
			}
			clickErr = appKitClick(target.window, target.point, down, flags, true)
			return true
		}); err != nil {
			return err
		}
		return clickErr
	}
	for _, locale := range []string{"zh", "tw", "en", "system"} {
		if err := n.library.SetSetting(ctx, "app.language", locale, state.PrivacyEpoch); err != nil {
			return fmt.Errorf("language save: %w", err)
		}
		settings, err := n.library.reader().CurrentPreferenceValues(ctx)
		if err != nil || settings["app.language"] != locale {
			return fmt.Errorf("language readback %s: %v", locale, err)
		}
		if err := wait("menu language "+locale, func() bool {
			return desktop.tray != nil && desktop.settings["app.language"] == locale && mainLanguage(locale).menuBarLabels()[1] != ""
		}); err != nil {
			return err
		}
		input := "right click"
		down, flags := uint(3), uint(0)
		if locale == "tw" {
			input = "Control-click"
			down, flags = 1, 1<<18
		}
		mygo.RunOnMain(func() {
			menu.labels = mainLanguage(locale).menuBarLabels()
			menu.seen = false
		})
		if err := click(down, flags); err != nil {
			return err
		}
		if err := wait(input+" opened five localized menu items in "+locale, func() bool {
			return menu.seen && n.window.IsVisible()
		}); err != nil {
			return err
		}
	}
	fmt.Println("verified language preferences through new desktop connections")
	toggleHistory := func() error {
		for _, visible := range []bool{false, true} {
			if err := click(1, 0); err != nil {
				return err
			}
			if err := wait(fmt.Sprintf("primary tray click visible=%v", visible), func() bool {
				return n.window.IsVisible() == visible && (!visible || n.history.State().ServiceInstanceId == state.ServiceInstanceId && n.resume == 0)
			}); err != nil {
				return err
			}
		}
		return nil
	}
	if err := toggleHistory(); err != nil {
		return err
	}
	for _, visible := range []bool{false, true} {
		if err := n.shell.SetTrayVisible(ctx, visible, state.PrivacyEpoch); err != nil {
			return fmt.Errorf("menu bar visibility: %w", err)
		}
		if err := wait(fmt.Sprintf("menu bar icon present=%v", visible), func() bool {
			return (desktop.tray != nil) == visible && (desktop.settings["app.hide_tray_icon"] == "true") != visible && (visibleMenuButton() != 0) == visible
		}); err != nil {
			return err
		}
	}
	if err := toggleHistory(); err != nil {
		return err
	}
	// Use the rebuilt status item and its real Settings target. Calling the
	// desktop method directly would miss an item bound to the wrong action.
	mygo.RunOnMain(func() {
		menu.openSettings, menu.seen = true, false
	})
	if err := click(3, 0); err != nil {
		return err
	}
	return wait("rebuilt status menu opens focused settings", func() bool {
		return menu.seen && n.window.IsVisible() && n.window.IsFocused() && n.showSettings && n.settingsUI != nil && n.resume == 0
	})
}

// AppKit retains retired status windows during menu bar animations. A
// removed button may still respond to performClick but has no live tray.
type statusClickTarget struct {
	button, window objc.ID
	number         int
	point          appKitPoint
}

func menuClickTarget() statusClickTarget {
	button := visibleMenuButton()
	if button == 0 || !objc.Send[bool](button, objc.RegisterName("isEnabled")) {
		return statusClickTarget{}
	}
	win := button.Send(objc.RegisterName("window"))
	number := int(win.Send(objc.RegisterName("windowNumber")))
	app := objc.ID(objc.GetClass("NSApplication")).Send(objc.RegisterName("sharedApplication"))
	if number <= 0 || app.Send(objc.RegisterName("windowWithWindowNumber:"), number) != win {
		return statusClickTarget{}
	}
	rect := objc.Send[appKitRect](button, objc.RegisterName("visibleRect"))
	if rect.W < 1 || rect.H < 1 {
		return statusClickTarget{}
	}
	center := appKitPoint{rect.X + rect.W/2, rect.Y + rect.H/2}
	convert := objc.RegisterName("convertPoint:toView:")
	inParent := objc.Send[appKitPoint](button, convert, center, button.Send(objc.RegisterName("superview")))
	hit := objc.Send[objc.ID](button, objc.RegisterName("hitTest:"), inParent)
	if hit == 0 || (hit != button && !objc.Send[bool](hit, objc.RegisterName("isDescendantOf:"), button)) {
		return statusClickTarget{}
	}
	return statusClickTarget{button, win, number, objc.Send[appKitPoint](button, convert, center, objc.ID(0))}
}

func visibleMenuButton() objc.ID {
	windows := objc.ID(objc.GetClass("NSApplication")).Send(objc.RegisterName("sharedApplication")).Send(objc.RegisterName("windows"))
	for i, count := uintptr(0), uintptr(windows.Send(objc.RegisterName("count"))); i < count; i++ {
		window := windows.Send(objc.RegisterName("objectAtIndex:"), i)
		if !objc.Send[bool](window, objc.RegisterName("isVisible")) {
			continue
		}
		button := findView(window.Send(objc.RegisterName("contentView")), objc.GetClass("NSStatusBarButton"))
		if button != 0 && button.Send(objc.RegisterName("target")) != 0 && button.Send(objc.RegisterName("action")) == objc.ID(objc.RegisterName("mygoTrayClicked:")) {
			return button
		}
	}
	return 0
}

// Observe only menus in this process. Cancel AppKit tracking on its next
// turn. Only the last menu should dispatch a command, after checking labels.
type menuObservation struct {
	observer     objc.ID
	center       objc.ID
	seen         bool
	openSettings bool
	labels       [5]string
}

func (m *menuObservation) start() error {
	selector := objc.RegisterName("checkMenu:")
	class, err := objc.RegisterClass("DZCMenuCheck", objc.GetClass("NSObject"), nil, nil, []objc.MethodDef{{
		Cmd: selector, Fn: func(_ objc.ID, _ objc.SEL, notification objc.ID) {
			menu := notification.Send(objc.RegisterName("object"))
			modes := objc.ID(objc.GetClass("NSArray")).Send(objc.RegisterName("arrayWithObject:"), darwinString("NSEventTrackingRunLoopMode"))
			loop := objc.ID(objc.GetClass("NSRunLoop")).Send(objc.RegisterName("currentRunLoop"))
			loop.Send(objc.RegisterName("performSelector:target:argument:order:modes:"), objc.RegisterName("cancelTrackingWithoutAnimation"), menu, 0, 0, modes)
			want := m.labels
			if int(menu.Send(objc.RegisterName("numberOfItems"))) != len(want) {
				return
			}
			for index, label := range want {
				item := menu.Send(objc.RegisterName("itemAtIndex:"), index)
				title := item.Send(objc.RegisterName("title"))
				if !objc.Send[bool](title, objc.RegisterName("isEqualToString:"), darwinString(label)) {
					return
				}
			}
			m.seen = true
			if m.openSettings {
				m.openSettings = false
				menu.Send(objc.RegisterName("performActionForItemAtIndex:"), 1)
			}
		},
	}})
	if err != nil {
		return err
	}
	m.observer = objc.ID(class).Send(objc.RegisterName("new"))
	m.center = objc.ID(objc.GetClass("NSNotificationCenter")).Send(objc.RegisterName("defaultCenter"))
	m.center.Send(objc.RegisterName("addObserver:selector:name:object:"), m.observer, selector, darwinString("NSMenuDidBeginTrackingNotification"), 0)
	return nil
}

func (m *menuObservation) stop() {
	m.center.Send(objc.RegisterName("removeObserver:"), m.observer)
	m.observer.Send(objc.RegisterName("release"))
}

type appKitPoint struct{ X, Y float64 }

// Post into NSApplication's queue so currentEvent carries the real button
// and modifier mask when MyGo dispatches the status item's action.
func appKitClick(win objc.ID, p appKitPoint, down, flags uint, enqueue bool) error {
	return appKitMouse(win, p, flags, enqueue, down, down+1)
}

func appKitMouse(win objc.ID, p appKitPoint, flags uint, enqueue bool, kinds ...uint) error {
	signature := objc.RegisterName("mouseEventWithType:location:modifierFlags:timestamp:windowNumber:context:eventNumber:clickCount:pressure:")
	var mouse func(objc.ID, objc.SEL, uint, appKitPoint, uint, float64, int, objc.ID, int, int, float32) objc.ID
	fn, err := purego.Dlsym(purego.RTLD_DEFAULT, "objc_msgSend")
	if err != nil {
		return err
	}
	purego.RegisterFunc(&mouse, fn)
	events := objc.ID(objc.GetClass("NSEvent"))
	number := int(win.Send(objc.RegisterName("windowNumber")))
	info := objc.ID(objc.GetClass("NSProcessInfo")).Send(objc.RegisterName("processInfo"))
	now := objc.Send[float64](info, objc.RegisterName("systemUptime"))
	for _, kind := range kinds {
		event := mouse(events, signature, kind, p, flags, now, number, 0, 0, 1, 1)
		if event == 0 {
			return fmt.Errorf("cannot construct AppKit click")
		}
		if enqueue {
			app := objc.ID(objc.GetClass("NSApplication")).Send(objc.RegisterName("sharedApplication"))
			app.Send(objc.RegisterName("postEvent:atStart:"), event, false)
		} else {
			win.Send(objc.RegisterName("sendEvent:"), event)
		}
	}
	return nil
}
