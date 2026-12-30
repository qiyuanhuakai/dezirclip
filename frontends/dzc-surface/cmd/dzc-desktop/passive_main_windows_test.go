package main

import (
	"fmt"
	"runtime"
	"testing"
	"time"
	"unsafe"

	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/winv"
	"golang.org/x/sys/windows"
)

// Exercise Win32 hit testing without moving the cursor, sending input or
// showing anything on the user's desktop. Never switch the input desktop.
func onPrivateDesktop(t *testing.T, run func()) {
	t.Helper()
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	old, _, _ := user32.NewProc("GetThreadDesktop").Call(uintptr(windows.GetCurrentThreadId()))
	if old == 0 {
		t.Skip("no desktop for this thread")
	}
	name, _ := windows.UTF16PtrFromString(fmt.Sprintf("DezirClipTest-%d-%d", windows.GetCurrentProcessId(), time.Now().UnixNano()))
	testDesktop, _, err := user32.NewProc("CreateDesktopW").Call(uintptr(unsafe.Pointer(name)), 0, 0, 0, 0x83, 0)
	if testDesktop == 0 {
		t.Skipf("private desktop unavailable: %v", err)
	}
	defer user32.NewProc("CloseDesktop").Call(testDesktop)
	bind := user32.NewProc("SetThreadDesktop")
	if ok, _, err := bind.Call(testDesktop); ok == 0 {
		t.Skipf("cannot bind test thread to private desktop: %v", err)
	}
	defer bind.Call(old)
	run()
}

func TestPassiveMainCoveredWindow(t *testing.T) {
	onPrivateDesktop(t, func() {
		create := func(flags uintptr) uintptr {
			class, _ := windows.UTF16PtrFromString("BUTTON")
			const popup = 0x80000000
			hwnd, _, err := user32.NewProc("CreateWindowExW").Call(flags, uintptr(unsafe.Pointer(class)), 0, popup,
				8, 8, 240, 200, 0, 0, 0, 0)
			if hwnd == 0 {
				t.Fatalf("create test window: %v", err)
			}
			user32.NewProc("ShowWindow").Call(hwnd, 4)
			return hwnd
		}
		const noActivate = 0x08000000
		main := create(noActivate)
		defer user32.NewProc("DestroyWindow").Call(main)
		if !passiveMainExposed(main) {
			t.Fatal("uncovered passive window was not reachable")
		}
		editor := create(0)
		defer user32.NewProc("DestroyWindow").Call(editor)
		user32.NewProc("SetActiveWindow").Call(editor)
		if !windows.IsWindowVisible(windows.HWND(main)) || passiveMainExposed(main) {
			t.Fatal("a covered window should reveal on the first press")
		}
		active := user32.NewProc("GetActiveWindow")
		before, _, _ := active.Call()
		if before != editor {
			t.Fatal("test editor failed to acquire activation")
		}
		raisePassiveMain(main)
		after, _, _ := active.Call()
		if !passiveMainExposed(main) || before != after {
			t.Fatalf("passive reveal failed or changed activation (%x -> %x)", before, after)
		}
	})
}

func TestWinVRegistrationHandoffOnPrivateDesktop(t *testing.T) {
	onPrivateDesktop(t, func() {
		register, unregister := user32.NewProc("RegisterHotKey"), user32.NewProc("UnregisterHotKey")
		// The user's resident or Explorer may own Win+V even on a private
		// desktop. Exercise the same Win32 conflict with Ctrl+Alt+Shift+F23.
		const oldID, newID, modifiers, key = 21, 22, 0x4007, 0x86
		claim := func(id uintptr) error {
			if ok, _, err := register.Call(0, id, modifiers, key); ok == 0 {
				return err
			}
			return nil
		}
		if err := claim(oldID); err != nil {
			t.Skipf("test accelerator reserved: %v", err)
		}
		defer unregister.Call(0, oldID)
		defer unregister.Call(0, newID)
		queue := make(chan func(), 1)
		keys := residentMainShortcuts{
			registered: make(map[string]bool),
			register: func(key string) error {
				if key != winv.Binding {
					t.Fatalf("unrecognized restored binding: %q", key)
				}
				return claim(newID)
			},
			read: func() (map[string]string, error) { return map[string]string{mainShortcutSetting: "Win+V"}, nil },
			post: func(f func()) { queue <- f },
		}
		defer keys.cancel()
		keys.refresh()
		if keys.registered[winv.Binding] {
			t.Fatal("Win+V registered twice during handoff")
		}
		if ok, _, err := unregister.Call(0, oldID); ok == 0 {
			t.Fatal(err)
		}
		select {
		case retry := <-queue:
			retry()
		case <-time.After(3 * time.Second):
			t.Fatal("Win+V not retried on the private desktop")
		}
		if !keys.registered[winv.Binding] || keys.timer != nil {
			t.Fatal("replacement resident did not acquire Win+V")
		}
	})
}
