package acceptance

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Attach only to a fresh console. Do not send input to the active desktop.
type pseudoTerminal struct {
	console, job, process windows.Handle
	keys, screen          *os.File
	mu                    sync.Mutex
	raw                   strings.Builder
	cells                 vtScreen
	stopped               chan struct{}
}

func (t *pseudoTerminal) close() {
	if t.job != 0 {
		windows.CloseHandle(t.job)
	}
	if t.process != 0 {
		windows.WaitForSingleObject(t.process, 3000)
		windows.CloseHandle(t.process)
	}
	if t.keys != nil {
		t.keys.Close()
	}
	if t.console != 0 {
		windows.ClosePseudoConsole(t.console)
	}
	if t.screen != nil {
		t.screen.Close()
	}
	if t.stopped != nil {
		<-t.stopped
	}
}
func (t *pseudoTerminal) pump() {
	defer close(t.stopped)
	data := make([]byte, 8192)
	for {
		n, err := t.screen.Read(data)
		if n > 0 {
			t.mu.Lock()
			if t.raw.Len() <= 4<<20 {
				t.raw.Write(data[:n])
			}
			answer := t.cells.feed(data[:n])
			t.mu.Unlock()
			if answer {
				_, _ = io.WriteString(t.keys, "\x1b[1;1R")
			}
		}
		if err != nil {
			return
		}
	}
}
func (t *pseudoTerminal) content() (string, string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.raw.String(), t.cells.text()
}
func newConsole(dir string, env []string, args ...string) (term *pseudoTerminal, err error) {
	t := &pseudoTerminal{}
	defer func() {
		if err != nil {
			t.close()
		}
	}()
	exe, err := exec.LookPath(args[0])
	if err != nil {
		return nil, err
	}
	input, w, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	t.keys = w
	defer input.Close()
	r, output, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	defer output.Close()
	t.screen = r
	if err = windows.CreatePseudoConsole(windows.Coord{X: 110, Y: 30}, windows.Handle(input.Fd()), windows.Handle(output.Fd()), 0, &t.console); err != nil {
		return nil, err
	}
	attrs, err := windows.NewProcThreadAttributeList(1)
	if err != nil {
		return nil, err
	}
	defer attrs.Delete()
	// This attribute receives the pseudo console handle itself, unlike the
	// pointer-to-value attributes in the rest of STARTUPINFOEX.
	update := windows.NewLazySystemDLL("kernel32.dll").NewProc("UpdateProcThreadAttribute")
	ok, _, e := update.Call(uintptr(unsafe.Pointer(attrs.List())), 0, windows.PROC_THREAD_ATTRIBUTE_PSEUDOCONSOLE, uintptr(t.console), unsafe.Sizeof(t.console), 0, 0)
	if ok == 0 {
		return nil, e
	}
	t.job, err = windows.CreateJobObject(nil, nil)
	if err != nil {
		return nil, err
	}
	var limits windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION
	limits.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
	if _, err = windows.SetInformationJobObject(t.job, windows.JobObjectExtendedLimitInformation, uintptr(unsafe.Pointer(&limits)), uint32(unsafe.Sizeof(limits))); err != nil {
		return nil, err
	}
	var si windows.StartupInfoEx
	si.Cb = uint32(unsafe.Sizeof(si))
	si.ProcThreadAttributeList = attrs.List()
	var pi windows.ProcessInformation
	block := environmentBlock(env)
	if err = windows.CreateProcess(windows.StringToUTF16Ptr(exe), windows.StringToUTF16Ptr(windows.ComposeCommandLine(args)), nil, nil, false,
		windows.EXTENDED_STARTUPINFO_PRESENT|windows.CREATE_UNICODE_ENVIRONMENT|windows.CREATE_SUSPENDED, &block[0], windows.StringToUTF16Ptr(dir), &si.StartupInfo, &pi); err != nil {
		return nil, err
	}
	defer windows.CloseHandle(pi.Thread)
	t.process = pi.Process
	if err = windows.AssignProcessToJobObject(t.job, t.process); err != nil {
		_ = windows.TerminateProcess(t.process, 1)
		return nil, err
	}
	t.stopped = make(chan struct{})
	go t.pump()
	if _, err = windows.ResumeThread(pi.Thread); err != nil {
		return nil, err
	}
	return t, nil
}

func consoleState() (state [4]uint32, err error) {
	for i, k := range []string{"CONIN$", "CONOUT$"} {
		h, e := windows.CreateFile(windows.StringToUTF16Ptr(k), windows.GENERIC_READ|windows.GENERIC_WRITE, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE, nil, windows.OPEN_EXISTING, 0, 0)
		if e != nil {
			return state, e
		}
		err = windows.GetConsoleMode(h, &state[i])
		windows.CloseHandle(h)
		if err != nil {
			return state, err
		}
	}
	if state[2], err = windows.GetConsoleCP(); err == nil {
		state[3], err = windows.GetConsoleOutputCP()
	}
	return state, err
}
func init() { terminalChild = observeConsole }

// Executed by the PTY parent with no inherited real profile. The child's
// stdout must contain just the selected value, even while the TUI is visible.
func observeConsole(args []string) error {
	// In a redirected CI step a pseudoconsole can inherit the runner's
	// standard handles. Give interactive editors the real console devices.
	if len(args) > 1 && args[0] == "editor" && (args[1] == "pwsh" || args[1] == "nu") && os.Getenv("DZC_TERMINAL_CASE") == "1" {
		in, e := os.OpenFile("CONIN$", os.O_RDWR, 0)
		if e != nil {
			return e
		}
		defer in.Close()
		out, e := os.OpenFile("CONOUT$", os.O_RDWR, 0)
		if e != nil {
			return e
		}
		defer out.Close()
		cmd := exec.Command(args[1], args[2:]...)
		cmd.Stdin, cmd.Stdout, cmd.Stderr = in, out, out
		return cmd.Run()
	}
	if len(args) < 1 || !filepath.IsAbs(args[0]) || filepath.Base(args[0]) != "dzc.exe" || os.Getenv("DZC_TERMINAL_CASE") != "1" {
		return errors.New("expected an isolated terminal case")
	}
	out, e := os.OpenFile("output", os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if e != nil {
		return e
	}
	defer out.Close()
	diag, e := os.OpenFile("diagnostic", os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if e != nil {
		return e
	}
	defer diag.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	before, err := consoleState()
	if err != nil {
		return err
	}
	cmd := exec.CommandContext(ctx, args[0], args[1:]...)
	cmd.Stdin = os.Stdin
	cmd.Stdout = out
	cmd.Stderr = diag
	if err = cmd.Start(); err != nil {
		return err
	}
	seen := false
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-ticker.C:
			state, e := consoleState()
			if e == nil && state[0]&windows.ENABLE_VIRTUAL_TERMINAL_INPUT != 0 {
				seen = true
			}
		case e := <-done:
			if e != nil && cmd.ProcessState == nil {
				return e
			}
			after, e := consoleState()
			if e != nil || before != after || !seen {
				return fmt.Errorf("terminal restoration mismatch, VT=%v: %v -> %v", seen, before, after)
			}
			if e = errors.Join(out.Sync(), diag.Sync()); e != nil {
				return e
			}
			screen, err := os.OpenFile("CONOUT$", os.O_WRONLY, 0)
			if err != nil {
				return err
			}
			defer screen.Close()
			_, err = fmt.Fprintf(screen, "DZC_TUI_DONE_%d\r\n", cmd.ProcessState.ExitCode())
			return err
		}
	}
}
