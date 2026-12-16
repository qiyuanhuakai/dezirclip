//! A process serial number identifies one application launch, unlike a reusable PID.
use crate::paste::{Channels, Desktop, PastePlan, PasteResolver};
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
    fn AXIsProcessTrusted() -> bool;
    fn dzc_ax_can_insert(pid: i32) -> bool;
    fn dzc_paste_bundle(pid: i32, buffer: *mut u8, size: usize) -> bool;
    fn dzc_ax_paste(pid: i32, text: *const u8, length: usize, probe: bool) -> bool;
    fn CGEventKeyboardSetUnicodeString(event: *mut c_void, length: usize, text: *const u16);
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

pub fn accessibility() -> bool {
    unsafe { AXIsProcessTrusted() }
}
pub fn permitted() -> bool {
    accessibility() || keyboard_permitted()
}
pub(crate) fn keyboard_permitted() -> bool {
    unsafe { CGPreflightPostEventAccess() }
}

pub struct PasteTarget {
    process: Process,
    pid: i32,
    launcher: i32,
    plan: PastePlan,
    app: String,
}
impl PasteTarget {
    pub fn capture(launcher: u32) -> Option<Self> {
        Self::refresh(launcher, None)
    }

    /// A nonactivating panel can become the active application while editing
    /// a search. Only that launcher may defer to its own live session target.
    /// A different foreground application always supersedes the old one.
    pub fn refresh(launcher: u32, previous: Option<Self>) -> Option<Self> {
        let (process, pid) = foreground()?;
        let launcher = i32::try_from(launcher).ok()?;
        if pid == std::process::id() as i32 || !permitted() {
            return None;
        }
        if pid == launcher {
            return previous.filter(|old| old.launcher == launcher && old.is_live());
        }
        let mut buffer = [0u8; 512];
        let app = if unsafe { dzc_paste_bundle(pid, buffer.as_mut_ptr(), buffer.len()) } {
            std::ffi::CStr::from_bytes_until_nul(&buffer)
                .ok()
                .and_then(|id| id.to_str().ok())
                .unwrap_or_default()
                .to_owned()
        } else {
            String::new()
        };
        Some(Self {
            process,
            pid,
            launcher,
            plan: PastePlan::Shortcut("cmd_v".into()),
            app,
        })
    }

    fn is_live(&self) -> bool {
        let mut pid = 0;
        // A reused PID cannot stand in for the process serial number captured
        // while the external app was active.
        unsafe { GetProcessPID(&self.process, &mut pid) == 0 && pid == self.pid }
    }

    pub fn restore(&self) -> bool {
        if !permitted() || !self.is_live() {
            return false;
        }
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

    pub fn plan(&mut self, setting: &str, kind: &str) -> PastePlan {
        let method = dzc_core::paste::for_app(setting, &self.app);
        let shortcut = keyboard_permitted();
        let auto_fallback = method == "auto" && !shortcut;
        // Probe the destination only when the result could affect this plan.
        // No menu traversal on the normal Command+V path.
        let ax = (auto_fallback || matches!(method, "special" | "direct" | "text_insert"))
            && accessibility();
        let special = ax
            && (auto_fallback || method == "special")
            && unsafe { dzc_ax_paste(self.pid, ptr::null(), 0, true) };
        let direct = ax
            && !special
            && matches!(kind, "text" | "code" | "url")
            && unsafe { dzc_ax_can_insert(self.pid) };
        self.plan = PasteResolver::resolve(
            Desktop::Mac,
            setting,
            &self.app,
            kind,
            Channels {
                shortcut,
                keyboard: shortcut,
                direct,
                special,
                ..Channels::default()
            },
        );
        self.plan.clone()
    }
    pub fn insert(&self, text: &str, current: impl Fn() -> bool) -> bool {
        if !current() || !self.is_current() || text.is_empty() {
            return false;
        }
        match self.plan {
            PastePlan::Direct => unsafe {
                dzc_ax_paste(self.pid, text.as_ptr(), text.len(), false)
            },
            PastePlan::Keyboard(ms) => {
                let mut units = [0u16; 2];
                for ch in text.chars() {
                    if !current()
                        || !self.is_current()
                        || !self.post(0, 0, ch.encode_utf16(&mut units))
                    {
                        return false;
                    }
                    thread::sleep(Duration::from_millis(ms.into()));
                }
                true
            }
            _ => false,
        }
    }
    pub fn send(&self) -> bool {
        if !self.is_current() {
            return false;
        }
        let method = match &self.plan {
            PastePlan::Special => return unsafe { dzc_ax_paste(self.pid, ptr::null(), 0, false) },
            PastePlan::Shortcut(method) => method.as_str(),
            _ => return false,
        };
        const SHIFT: u64 = 1 << 17;
        const CTRL: u64 = 1 << 18;
        const ALT: u64 = 1 << 19;
        const CMD: u64 = 1 << 20;
        let (key, flags) = match method {
            "cmd_v" => (9, CMD),
            "ctrl_v" => (9, CTRL),
            "shift_insert" => (114, SHIFT),
            "ctrl_shift_v" => (9, SHIFT | CTRL),
            _ => {
                let Some(chord) = method.strip_prefix("custom:") else {
                    return false;
                };
                let lower = chord.to_ascii_lowercase();
                let Some((mods, key)) = lower.rsplit_once('+') else {
                    return false;
                };
                let mut flags = 0;
                for part in mods.split('+') {
                    flags |= match part {
                        "cmd" => CMD,
                        "ctrl" => CTRL,
                        "shift" => SHIFT,
                        "alt" => ALT,
                        _ => return false,
                    };
                }
                let code = if key == "insert" {
                    114
                } else {
                    let Some(code) = b"asdfhgzxcv.bqweryt123465=97-80]ou[ip.lj'k;.,/.nm"
                        .iter()
                        .position(|c| Some(c) == key.as_bytes().first())
                    else {
                        return false;
                    };
                    code as u16
                };
                (code, flags)
            }
        };
        self.post(key, flags, &[])
    }

    fn post(&self, key: u16, flags: u64, text: &[u16]) -> bool {
        if !keyboard_permitted() {
            return false;
        }
        unsafe {
            let down = CGEventCreateKeyboardEvent(ptr::null(), key, true);
            let up = CGEventCreateKeyboardEvent(ptr::null(), key, false);
            let ready = !down.is_null() && !up.is_null() && self.is_current();
            for event in [down, up] {
                if ready {
                    CGEventSetFlags(event, flags);
                    if !text.is_empty() {
                        CGEventKeyboardSetUnicodeString(event, text.len(), text.as_ptr())
                    }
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
