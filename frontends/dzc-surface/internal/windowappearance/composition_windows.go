package windowappearance

import (
	"fmt"
	"syscall"
	"unsafe"

	"github.com/ebitengine/purego"
	"golang.org/x/sys/windows"
)

// Only the composition thread owns these WinRT interfaces. A visual in the
// lower desktop target can sample behind our HWND, without granting the
// application access to any screen pixels. MyGo draws in its own child HWND.
var (
	combase      = windows.NewLazySystemDLL("combase.dll")
	createString = combase.NewProc("WindowsCreateString")
	deleteString = combase.NewProc("WindowsDeleteString")
	activate     = combase.NewProc("RoActivateInstance")
	createQueue  = windows.NewLazySystemDLL("coremessaging.dll").NewProc("CreateDispatcherQueueController")
)

type winObject struct{ vtable *[40]uintptr }

func checkHR(name string, hr uintptr) error {
	if int32(hr) < 0 {
		return fmt.Errorf("%s: HRESULT %#08x", name, uint32(hr))
	}
	return nil
}

func (o *winObject) release() {
	if o != nil {
		syscall.SyscallN(o.vtable[2], uintptr(unsafe.Pointer(o)))
	}
}

// Release the compositor's resources on their owner thread, before releasing
// the interface. Both DesktopWindowTarget and Compositor implement IClosable.
func (o *winObject) close() {
	if o == nil {
		return
	}
	if closer, err := o.query("30d5a829-7fa4-4026-83bb-d75bae4ea99e"); err == nil {
		syscall.SyscallN(closer.vtable[6], uintptr(unsafe.Pointer(closer)))
		closer.release()
	}
	o.release()
}

func (o *winObject) query(iid string) (*winObject, error) {
	id, err := windows.GUIDFromString("{" + iid + "}")
	if err != nil {
		return nil, err
	}
	var out *winObject
	hr, _, _ := syscall.SyscallN(o.vtable[0], uintptr(unsafe.Pointer(o)), uintptr(unsafe.Pointer(&id)), uintptr(unsafe.Pointer(&out)))
	return out, checkHR("QueryInterface "+iid, hr)
}

func (o *winObject) create(name string, slot int, arg ...uintptr) (*winObject, error) {
	var out *winObject
	// Keep the out parameter in the syscall expression.
	var hr uintptr
	switch len(arg) {
	case 0:
		hr, _, _ = syscall.SyscallN(o.vtable[slot], uintptr(unsafe.Pointer(o)), uintptr(unsafe.Pointer(&out)))
	case 1:
		hr, _, _ = syscall.SyscallN(o.vtable[slot], uintptr(unsafe.Pointer(o)), arg[0], uintptr(unsafe.Pointer(&out)))
	case 2:
		hr, _, _ = syscall.SyscallN(o.vtable[slot], uintptr(unsafe.Pointer(o)), arg[0], arg[1], uintptr(unsafe.Pointer(&out)))
	default:
		return nil, fmt.Errorf("%s: unsupported argument count %d", name, len(arg))
	}
	return out, checkHR(name, hr)
}

func (o *winObject) set(name string, slot int, arg *winObject) error {
	hr, _, _ := syscall.SyscallN(o.vtable[slot], uintptr(unsafe.Pointer(o)), uintptr(unsafe.Pointer(arg)))
	return checkHR(name, hr)
}

// Vector2 is a homogeneous floating-point aggregate on Windows ARM64.
// Let purego marshal it instead of packing two floats into an integer.
type vector2 struct{ X, Y float32 }
type setVector func(*winObject, vector2) int32

func (o *winObject) setter(slot int) setVector {
	var set setVector
	purego.RegisterFunc(&set, o.vtable[slot])
	return set
}

// MyGo runs a single STA for the lifetime of the UI. The thread owns one
// dispatcher queue, independent of how many previews are opened and closed.
var dispatcher *winObject

func newCompositor() (*winObject, error) {
	if dispatcher == nil {
		if err := createQueue.Find(); err != nil {
			return nil, err
		}
		type queueOptions struct{ Size, Thread, Apartment uint32 }
		var current func(queueOptions, **winObject) int32
		purego.RegisterFunc(&current, createQueue.Addr())
		// DQTYPE_THREAD_CURRENT, DQTAT_COM_NONE (MyGo already initialized COM).
		hr := current(queueOptions{12, 2, 0}, &dispatcher)
		if hr < 0 && uint32(hr) != 0x800700b7 { // ERROR_ALREADY_EXISTS
			return nil, checkHR("CreateDispatcherQueueController", uintptr(hr))
		}
	}
	const class = "Windows.UI.Composition.Compositor"
	wide, err := windows.UTF16PtrFromString(class)
	if err != nil {
		return nil, err
	}
	var name uintptr
	hr, _, _ := createString.Call(uintptr(unsafe.Pointer(wide)), uintptr(len(class)), uintptr(unsafe.Pointer(&name)))
	if err = checkHR("WindowsCreateString", hr); err != nil {
		return nil, err
	}
	defer deleteString.Call(name)
	var object *winObject
	hr, _, _ = activate.Call(name, uintptr(unsafe.Pointer(&object)))
	if err = checkHR(class, hr); err != nil {
		return nil, err
	}
	defer object.release()
	return object.query("b403ca50-7f8c-4e83-985f-cc45060036d8") // ICompositor
}

// Interface IDs and method slots follow windows.ui.composition.h and
// windows.ui.composition.interop.h. Factories return the default interface
// of the runtime class, which can differ from the required base interface.
func (o *winObject) target(hwnd windows.HWND) (*winObject, error) {
	interop, err := o.query("29e691fa-4567-4dca-b319-d0f207eb6807") // ICompositorDesktopInterop
	if err != nil {
		return nil, err
	}
	defer interop.release()
	desktop, err := interop.create("CreateDesktopWindowTarget", 3, uintptr(hwnd), 0)
	if err != nil {
		return nil, err
	}
	defer desktop.release()
	return desktop.query("a1bea8ba-d726-4663-8129-6b5e7927ffa6") // ICompositionTarget
}

func (o *winObject) roundedClip(visual *winObject) (result *winObject, err error) {
	factory, err := o.query("48ea31ad-7fcd-4076-a79c-90cc4b852c9b") // ICompositor5
	if err != nil {
		return nil, err
	}
	defer factory.release()
	shape, err := factory.create("CreateRoundedRectangleGeometry", 20)
	if err != nil {
		return nil, err
	}
	defer func() {
		if err != nil {
			shape.release()
		}
	}()
	geometry, err := shape.query("e985217c-6a17-4207-abd8-5fd3dd612a9d") // ICompositionGeometry
	if err != nil {
		return nil, err
	}
	defer geometry.release()
	clips, err := o.query("7a38b2bd-cec8-4eeb-830f-d8d07aedebc3") // ICompositor6
	if err != nil {
		return nil, err
	}
	defer clips.release()
	clip, err := clips.create("CreateGeometricClipWithGeometry", 7, uintptr(unsafe.Pointer(geometry)))
	if err != nil {
		return nil, err
	}
	defer clip.release()
	base, err := clip.query("1ccd2a52-cfc7-4ace-9983-146bb8eb6a3c") // ICompositionClip
	if err != nil {
		return nil, err
	}
	defer base.release()
	if err = visual.set("SetClip", 15, base); err != nil {
		return nil, err
	}
	return shape, nil
}

func (o *winObject) hostVisual() (*winObject, error) {
	factory, err := o.query("c9dd8ef0-6eb1-4e3c-a658-675d9c64d4ab") // ICompositor3
	if err != nil {
		return nil, err
	}
	defer factory.release()
	host, err := factory.create("CreateHostBackdropBrush", 6)
	if err != nil {
		return nil, err
	}
	defer host.release()
	brush, err := host.query("ab0d7608-30c0-40e9-b568-b60a6bd1fb46") // ICompositionBrush
	if err != nil {
		return nil, err
	}
	defer brush.release()
	sprite, err := o.create("CreateSpriteVisual", 22)
	if err != nil {
		return nil, err
	}
	defer sprite.release()
	if err = sprite.set("SetBrush", 7, brush); err != nil {
		return nil, err
	}
	return sprite.query("117e202d-a859-4c89-873b-c2aa566788e3") // IVisual
}
