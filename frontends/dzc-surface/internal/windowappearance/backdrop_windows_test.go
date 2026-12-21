package windowappearance

import (
	"runtime"
	"testing"
	"unsafe"

	"golang.org/x/sys/windows"
)

// A hidden stock control is enough to exercise the real parent-window
// style transition. No display capture, GPU or logged-in session required.
func TestBackdropRestoresChildClipping(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	const popup = 0x80000000
	class, err := windows.UTF16PtrFromString("STATIC")
	if err != nil {
		t.Fatal(err)
	}
	for _, flags := range []uintptr{popup, popup | clipChildren} {
		hwnd, _, err := user.NewProc("CreateWindowExW").Call(0, uintptr(unsafe.Pointer(class)), 0,
			flags, 0, 0, 100, 80, 0, 0, 0, 0)
		if hwnd == 0 {
			t.Fatal(err)
		}
		defer user.NewProc("DestroyWindow").Call(hwnd)
		before, _, _ := windowStyle.Call(hwnd, gwlStyle)
		b := hostBackdrop{hwnd: windows.HWND(hwnd)}
		for range 2 {
			if err := b.clipChild(false); err != nil {
				t.Fatal(err)
			}
			current, _, _ := windowStyle.Call(hwnd, gwlStyle)
			if current != before&^clipChildren {
				t.Fatalf("before %#x, with backdrop %#x", before, current)
			}
		}
		b.close()
		if after, _, _ := windowStyle.Call(hwnd, gwlStyle); after != before {
			t.Fatalf("before %#x, after detach %#x", before, after)
		}
	}
}
