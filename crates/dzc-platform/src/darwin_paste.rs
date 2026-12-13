//! A process serial number identifies one application launch, unlike a reusable PID.
use std::{ffi::c_void, ptr, thread, time::Duration};
#[repr(C)]
#[derive(Default, Clone, Copy, PartialEq, Eq)]
struct Process {
    high: u32,
    low: u32,
}

#[link(name = "ApplicationServices", kind = "framework")]
unsafe extern "C" {
    fn GetFrontProcess(process: *mut Process) -> i32;
    fn GetProcessPID(process: *const Process, pid: *mut i32) -> i32;
    fn SetFrontProcess(process: *const Process) -> i32;
    fn CGPreflightPostEventAccess() -> bool;
    fn CGEventCreateKeyboardEvent(source: *const c_void, key: u16, down: bool) -> *mut c_void;
    fn CGEventSetFlags(event: *mut c_void, flags: u64);
    fn CGEventPostToPid(pid: i32, event: *mut c_void);
    fn CFRelease(value: *const c_void);
}

fn foreground() -> Option<(Process, i32)> {
    let mut process = Process::default();
    let mut pid = 0;
    // Both out parameters are initialized before use and checked for failure.
    unsafe {
        (GetFrontProcess(&mut process) == 0 && GetProcessPID(&process, &mut pid) == 0 && pid > 1)
            .then_some((process, pid))
    }
}

pub fn permitted() -> bool {
    unsafe { CGPreflightPostEventAccess() }
}

pub struct PasteTarget {
    process: Process,
    pid: i32,
    launcher: i32,
}
impl PasteTarget {
    pub fn capture(launcher: u32) -> Option<Self> {
        let (process, pid) = foreground()?;
        (pid != launcher as i32 && pid != std::process::id() as i32 && permitted()).then_some(
            Self {
                process,
                pid,
                launcher: launcher as i32,
            },
        )
    }
    pub fn restore(&self) -> bool {
        let Some((current, pid)) = foreground() else {
            return false;
        };
        if current == self.process && pid == self.pid {
            return true;
        }
        // Never activate a stale destination over a newly selected application.
        if pid != self.launcher || unsafe { SetFrontProcess(&self.process) } != 0 {
            return false;
        }
        for _ in 0..35 {
            thread::sleep(Duration::from_millis(10));
            match foreground() {
                Some(pair) if pair == (self.process, self.pid) => return true,
                Some((_, pid)) if pid == self.launcher => {}
                _ => return false,
            }
        }
        false
    }
    pub fn is_current(&self) -> bool {
        permitted() && foreground() == Some((self.process, self.pid))
    }

    pub fn send(&self) -> bool {
        if !self.is_current() {
            return false;
        }
        // Post both edges only to the app that owned the captured destination.
        unsafe {
            let down = CGEventCreateKeyboardEvent(ptr::null(), 9, true);
            let up = CGEventCreateKeyboardEvent(ptr::null(), 9, false);
            let ready = !down.is_null() && !up.is_null();
            for event in [down, up] {
                if ready {
                    CGEventSetFlags(event, 1 << 20);
                    CGEventPostToPid(self.pid, event);
                }
                if !event.is_null() {
                    CFRelease(event)
                }
            }
            ready
        }
    }
}
