package windowappearance

import (
	"os"
	"runtime"
	"syscall"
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
func TestDesktopLensSourceEligibility(t *testing.T) {
	const desktop = 0x200080 // observed Progman extended style on Windows 11
	self := windows.GetCurrentProcessId()
	other := self + 1
	if !eligibleLensSource(other, desktop) || !eligibleLensSource(other, 0) {
		t.Fatal("desktop and conventional windows must reach DWM")
	}
	if eligibleLensSource(0, desktop) || eligibleLensSource(self, desktop) ||
		eligibleLensSource(other, desktop|0x80000) || eligibleLensSource(other, desktop|0x20) {
		t.Fatal("unknown owners, local windows and overlays must only occlude")
	}
}

func TestGlassHostBrushDoesNotCoverContours(t *testing.T) {
	for _, mode := range []string{"light", "dark"} {
		f := Builtin(LiquidGlass, mode)
		if f.Radius <= 0 || f.HostBrush() != Available(LiquidGlass) || f.Contour().HostBrush() || (Frame{}).HostBrush() {
			t.Fatalf("unexpected glass geometry or host brush: %+v", f)
		}
	}
}

func TestHiddenLiquidGlassCompositor(t *testing.T) {
	if os.Getenv("DZC_VERIFY_WINDOWS_GLASS") != "1" {
		t.Skip("requires interactive Windows 11 with DWM")
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if err := windows.CoInitializeEx(0, windows.COINIT_APARTMENTTHREADED); err != nil {
		t.Fatal(err)
	}
	defer windows.CoUninitialize()
	class, err := windows.UTF16PtrFromString("STATIC")
	if err != nil {
		t.Fatal(err)
	}
	hwnd, _, err := user.NewProc("CreateWindowExW").Call(0, uintptr(unsafe.Pointer(class)), 0,
		0x80000000|clipChildren, 0, 0, 420, 610, 0, 0, 0, 0)
	if hwnd == 0 {
		t.Fatal(err)
	}
	defer user.NewProc("DestroyWindow").Call(hwnd)
	b := hostBackdrop{hwnd: windows.HWND(hwnd), frame: Builtin(LiquidGlass, "dark").WithGlassOpacity(0)}
	defer b.close()
	if err := b.open(); err != nil {
		t.Fatal(err)
	}
	visual, target := b.visual, b.target
	for _, percent := range []int{0, 1, 25, 65, 100, 0, 0, 65} {
		if err := b.show(percent); err != nil {
			t.Fatal(err)
		}
		root, err := b.target.create("GetRoot", 6)
		if err != nil {
			t.Fatal(err)
		}
		root.release()
		if (root == nil) != (percent == 0) || b.visual != visual || b.target != target {
			t.Fatalf("unexpected composition root at %d%%", percent)
		}
		if percent > 0 {
			var value float32
			hr, _, _ := syscall.SyscallN(visual.vtable[22], uintptr(unsafe.Pointer(visual)), uintptr(unsafe.Pointer(&value)))
			if err := checkHR("Visual.get_Opacity", hr); err != nil || value != float32(percent)/100 {
				t.Fatalf("visual at %d%%: value %g, err %v", percent, value, err)
			}
		}
	}
	if ok, _, err := setPos.Call(hwnd, 0, 0, 0, 550, 410, 0x0016); ok == 0 {
		t.Fatal(err)
	}
	if err := b.resize(); err != nil {
		t.Fatal(err)
	}
}
