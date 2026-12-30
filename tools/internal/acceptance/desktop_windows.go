package acceptance

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

func platformScenarios() []scenario {
	return append([]scenario{{"desktop", "windows-viewer", "windows", 2, windowsViewer}}, windowsInteractions()...)
}

var user = windows.NewLazySystemDLL("user32.dll")
var createDesktop = user.NewProc("CreateDesktopW")
var closeDesktop = user.NewProc("CloseDesktop")
var enumDesktop = user.NewProc("EnumDesktopWindows")
var getTitle = user.NewProc("GetWindowTextW")
var getOwner = user.NewProc("GetWindowThreadProcessId")
var visible = user.NewProc("IsWindowVisible")
var setWindowPos = user.NewProc("SetWindowPos")
var windowRect = user.NewProc("GetWindowRect")
var postMessage = user.NewProc("PostMessageW")

type windowMatch struct {
	pid   uint32
	title string
	hwnd  uintptr
}

func (m *windowMatch) on(desk uintptr) uintptr {
	m.hwnd = 0
	enumDesktop.Call(desk, viewerCallback, uintptr(unsafe.Pointer(m)))
	runtime.KeepAlive(m)
	return m.hwnd
}

var viewerCallback = windows.NewCallback(func(w uintptr, ptr unsafe.Pointer) uintptr {
	m := (*windowMatch)(ptr)
	var pid uint32
	getOwner.Call(w, uintptr(unsafe.Pointer(&pid)))
	if pid != m.pid {
		return 1
	}
	ok, _, _ := visible.Call(w)
	if ok == 0 {
		return 1
	}
	var title [256]uint16
	getTitle.Call(w, uintptr(unsafe.Pointer(&title[0])), uintptr(len(title)))
	if windows.UTF16ToString(title[:]) != m.title {
		return 1
	}
	m.hwnd = w
	return 0
})

func environmentBlock(env []string) []uint16 {
	keys := map[string]string{}
	for _, entry := range env {
		if k, _, ok := strings.Cut(entry, "="); ok && k != "" {
			keys[strings.ToUpper(k)] = entry
		}
	}
	names := make([]string, 0, len(keys))
	for k := range keys {
		names = append(names, k)
	}
	slices.Sort(names)
	var block []uint16
	for _, k := range names {
		block = append(block, windows.StringToUTF16(keys[k])...)
	}
	return append(block, 0)
}

// The fixture desktop is never switched to the interactive station. An
// offline preview cannot claim capture ownership or change the real profile.
func windowsViewer(s *suite) (err error) {
	app := s.binary("dzc-desktop")
	if err = require(app); err != nil {
		return err
	}
	p, err := scratch()
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, p.close()) }()
	name := windows.StringToUTF16Ptr("DezirClip-" + filepath.Base(p.dir))
	desk, _, e := createDesktop.Call(uintptr(unsafe.Pointer(name)), 0, 0, 0, 0x000F01FF, 0)
	if desk == 0 {
		return fmt.Errorf("create private desktop: %w", e)
	}
	defer closeDesktop.Call(desk)
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(job)
	var limits windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION
	limits.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
	if _, err = windows.SetInformationJobObject(job, windows.JobObjectExtendedLimitInformation, uintptr(unsafe.Pointer(&limits)), uint32(unsafe.Sizeof(limits))); err != nil {
		return err
	}
	var si windows.StartupInfo
	si.Cb = uint32(unsafe.Sizeof(si))
	si.Desktop = name
	var pi windows.ProcessInformation
	cmd := windows.ComposeCommandLine([]string{app, "--theme-preview", "--source", filepath.Join(s.root, "skills/dezirclip-theme/assets/forest.theme.json"), "--language", "en", "--time-ms", "0"})
	block := environmentBlock(append(p.env, "MYGO_GPU=0"))
	if err = windows.CreateProcess(windows.StringToUTF16Ptr(app), windows.StringToUTF16Ptr(cmd), nil, nil, false,
		windows.CREATE_UNICODE_ENVIRONMENT|windows.CREATE_SUSPENDED, &block[0], windows.StringToUTF16Ptr(p.dir), &si, &pi); err != nil {
		return err
	}
	defer windows.CloseHandle(pi.Process)
	defer windows.CloseHandle(pi.Thread)
	if err = windows.AssignProcessToJobObject(job, pi.Process); err != nil {
		_ = windows.TerminateProcess(pi.Process, 1)
		return err
	}
	defer func() {
		if code, _ := windows.WaitForSingleObject(pi.Process, 0); code != windows.WAIT_OBJECT_0 {
			_ = windows.TerminateJobObject(job, 1)
			_, _ = windows.WaitForSingleObject(pi.Process, 5000)
		}
	}()
	if _, err = windows.ResumeThread(pi.Thread); err != nil {
		return err
	}
	owner := &windowMatch{pid: pi.ProcessId, title: "DezirClip · Theme preview"}
	var hwnd uintptr
	if err = until(s, 15*time.Second, "offline preview on private desktop", func() bool {
		hwnd = owner.on(desk)
		status, _ := windows.WaitForSingleObject(pi.Process, 0)
		return hwnd != 0 || status == windows.WAIT_OBJECT_0
	}); err != nil {
		return err
	}
	if hwnd == 0 {
		var code uint32
		_ = windows.GetExitCodeProcess(pi.Process, &code)
		return fmt.Errorf("preview exited before first window (%d)", code)
	}
	size := func() (int32, int32) {
		var r windows.Rect
		windowRect.Call(hwnd, uintptr(unsafe.Pointer(&r)))
		return r.Right - r.Left, r.Bottom - r.Top
	}
	// The first visible frame may still have the system's creation size.
	// Let the viewer finish applying its initial DPI and minimum bounds.
	w, h := size()
	stable := time.Now()
	if err = until(s, 5*time.Second, "initial viewer layout", func() bool {
		if a, b := size(); a != w || b != h {
			w, h, stable = a, b, time.Now()
		}
		return w > 100 && h > 100 && time.Since(stable) >= 250*time.Millisecond
	}); err != nil {
		return fmt.Errorf("%w (last size %dx%d)", err, w, h)
	}
	// Never require more room than the work area provides. A 970x790
	// preview on a hosted desktop can be at its full available height.
	wantW, wantH := w-24, h-48
	// SWP_NOACTIVATE | SWP_NOZORDER | SWP_NOMOVE | SWP_ASYNCWINDOWPOS
	if ok, _, e := setWindowPos.Call(hwnd, 0, 0, 0, uintptr(wantW), uintptr(wantH), 0x4016); ok == 0 {
		return e
	}
	if err = until(s, 4*time.Second, "viewer resize", func() bool { a, b := size(); return a == wantW && b == wantH }); err != nil {
		a, b := size()
		return fmt.Errorf("%w (start %dx%d, requested %dx%d, observed %dx%d)", err, w, h, wantW, wantH, a, b)
	}
	if owner.on(desk) != hwnd {
		return errors.New("preview window replaced on resize")
	}
	if ok, _, e := postMessage.Call(hwnd, 0x0010, 0, 0); ok == 0 {
		return e
	}
	if state, e := windows.WaitForSingleObject(pi.Process, 6000); e != nil || state != windows.WAIT_OBJECT_0 {
		return errors.New("preview did not close")
	}
	var code uint32
	if err = windows.GetExitCodeProcess(pi.Process, &code); err != nil || code != 0 {
		return fmt.Errorf("preview closed with %d", code)
	}
	if owner.on(desk) != 0 {
		return errors.New("preview orphan window")
	}
	if _, e := os.Stat(p.db); !errors.Is(e, os.ErrNotExist) {
		return errors.New("offline preview opened profile")
	}
	return nil
}
