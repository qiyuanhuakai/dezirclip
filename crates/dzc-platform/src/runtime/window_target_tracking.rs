//! Preserve the last editor across Explorer tray activation. No content is read.
use super::{PlatformError, PlatformResult, Capability, WindowsBoundPaste};
use crate::ipc::ProcessExit;
use dzc_protocol::wire::WindowsPasteTarget;
use std::{collections::VecDeque, sync::{Condvar, Mutex, OnceLock}, time::{Duration, Instant}};
use windows::Win32::{
    Foundation::HWND,
    UI::{Accessibility::{SetWinEventHook, UnhookWinEvent, HWINEVENTHOOK},
        WindowsAndMessaging::{DispatchMessageW, GetForegroundWindow, GetMessageW, GetWindowThreadProcessId,
            TranslateMessage, MSG, EVENT_SYSTEM_FOREGROUND, OBJID_WINDOW, WINEVENT_OUTOFCONTEXT}},
};

struct Observed {
    target: WindowsPasteTarget,
    identity: WindowsBoundPaste,
    was_foreground: bool,
}

enum ForegroundObservation<T> {
    Target(T),
    Shell,
    Unavailable,
}

struct ForegroundHistory<T> {
    foreground: usize,
    recent: VecDeque<(usize, T)>,
}

impl<T> ForegroundHistory<T> {
    const fn new() -> Self {
        Self {
            foreground: 0,
            recent: VecDeque::new(),
        }
    }

    fn observe(&mut self, window: usize, observation: ForegroundObservation<T>) {
        self.foreground = window;
        match observation {
            ForegroundObservation::Target(target) => {
                self.recent.retain(|(hwnd, _)| *hwnd != window);
                self.recent.push_front((window, target));
                self.recent.truncate(8);
            }
            ForegroundObservation::Shell => {}
            // The next editor cannot inherit an older target after a failure to bind this one.
            ForegroundObservation::Unavailable => self.recent.clear(),
        }
    }

    fn candidates(&self, foreground: usize) -> Option<impl Iterator<Item = &T>> {
        (foreground != 0 && self.foreground == foreground)
            .then(|| self.recent.iter().map(|(_, target)| target))
    }
}

const FOREGROUND_OBSERVATION_BUDGET: Duration = Duration::from_millis(100);
static RECENT: Mutex<ForegroundHistory<Observed>> = Mutex::new(ForegroundHistory::new());
static FOREGROUND_OBSERVED: Condvar = Condvar::new();

fn failed() -> PlatformError { PlatformError::failed(Capability::AutoPaste) }

fn observe(window: HWND) {
    let was_foreground = unsafe { GetForegroundWindow() } == window;
    let observation = if window.0.is_null() {
        ForegroundObservation::Unavailable
    } else if crate::windows_input::is_system_focus_window(window) {
        ForegroundObservation::Shell
    } else {
        match WindowsBoundPaste::describe(window).and_then(|target|
            WindowsBoundPaste::remember(&target).map(|identity| Observed { target, identity, was_foreground }))
        {
            Ok(target) => ForegroundObservation::Target(target),
            Err(_) => ForegroundObservation::Unavailable,
        }
    };
    if let Ok(mut history) = RECENT.lock() {
        history.observe(window.0 as usize, observation);
        FOREGROUND_OBSERVED.notify_all();
    }
}

unsafe extern "system" fn foreground(
    _: HWINEVENTHOOK,
    event: u32,
    window: HWND,
    object: i32,
    child: i32,
    _: u32,
    _: u32,
) {
    // Out-of-context foreground events arrive in order. A valid event can
    // describe a window that has already handed foreground to our desktop.
    if event == EVENT_SYSTEM_FOREGROUND && object == OBJID_WINDOW.0 && child == 0 {
        observe(window);
    }
}

pub(super) fn start() -> PlatformResult<()> {
    static STARTED: OnceLock<bool> = OnceLock::new();
    if *STARTED.get_or_init(|| {
        let (send, receive) = std::sync::mpsc::sync_channel(1);
        let worker = std::thread::Builder::new().name("desktop-focus".into()).spawn(move || unsafe {
            let hook = SetWinEventHook(EVENT_SYSTEM_FOREGROUND, EVENT_SYSTEM_FOREGROUND, None,
                Some(foreground), 0, 0, WINEVENT_OUTOFCONTEXT);
            if hook.0.is_null() { let _ = send.send(false); return; }
            observe(GetForegroundWindow());
            let _ = send.send(true);
            let mut message = MSG::default();
            while GetMessageW(&mut message, None, 0, 0).0 > 0 {
                let _ = TranslateMessage(&message);
                DispatchMessageW(&message);
            }
            let _ = UnhookWinEvent(hook);
        });
        worker.is_ok() && receive.recv().unwrap_or(false)
    }) { Ok(()) } else { Err(failed()) }
}

fn corroborates_foreground(candidate: &str, was_foreground: bool, expected: Option<&str>) -> bool {
    match expected {
        Some(window) => candidate == window,
        None => was_foreground,
    }
}

pub(super) fn previous(
    peer_pid: u32,
    peer: &ProcessExit,
    expected_foreground_before_activation: Option<&str>,
) -> PlatformResult<(WindowsPasteTarget, WindowsBoundPaste)> {
    let current = unsafe { GetForegroundWindow() };
    let mut pid = 0;
    unsafe { GetWindowThreadProcessId(current, Some(&mut pid)); }
    // The fallback applies only to our own foreground or the shell. An unrelated
    // foreground app must use the normal, strict foreground capture instead.
    if !crate::windows_input::is_system_focus_window(current) && pid != peer_pid
        && !peer.shares_executable(pid).map_err(|_| failed())? { return Err(failed()); }
    let current_window = current.0 as usize;
    if current_window == 0 {
        return Err(failed());
    }
    let deadline = Instant::now() + FOREGROUND_OBSERVATION_BUDGET;
    let mut recent = RECENT.lock().map_err(|_| failed())?;
    loop {
        if unsafe { GetForegroundWindow() } != current {
            return Err(failed());
        }
        if let Some(candidates) = recent.candidates(current_window) {
            for value in candidates {
                if value.target.pid == peer_pid || peer.shares_executable(value.target.pid).map_err(|_| failed())? {
                    continue;
                }
                if corroborates_foreground(&value.target.hwnd, value.was_foreground, expected_foreground_before_activation) {
                    if expected_foreground_before_activation.is_some() {
                        value.identity.check_observed_focus()?;
                    } else {
                        value.identity.check_identity()?;
                    }
                    let bound = WindowsBoundPaste::remember(&value.target)?;
                    if unsafe { GetForegroundWindow() } != current {
                        return Err(failed());
                    }
                    return Ok((value.target.clone(), bound));
                }
                // The preceding editor may still be queued. Never satisfy the
                // observation by walking farther back in the editor history.
                break;
            }
            if expected_foreground_before_activation.is_none() {
                return Err(failed());
            }
        }
        let remaining = deadline.saturating_duration_since(Instant::now());
        if remaining.is_zero() {
            return Err(failed());
        }
        recent = FOREGROUND_OBSERVED.wait_timeout(recent, remaining).map_err(|_| failed())?.0;
    }
}

#[cfg(test)]
mod tests {
    use super::{ForegroundHistory, ForegroundObservation::*, corroborates_foreground};

    #[test]
    fn queued_handoff_retains_the_last_window_when_editors_share_a_thread() {
        let mut history = ForegroundHistory::new();
        let editor_a = (11, 7);
        let editor_b = (22, 7);
        let desktop = (33, 9);

        history.observe(editor_a.0, Target(editor_a));
        // The app can already be foreground when the observer receives B.
        history.observe(editor_b.0, Target(editor_b));
        assert!(history.candidates(desktop.0).is_none());
        history.observe(desktop.0, Target(desktop));

        let previous = history.candidates(desktop.0).unwrap().find(|candidate| candidate.1 != desktop.1);
        assert_eq!(previous, Some(&editor_b));
    }

    #[test]
    fn repeating_the_same_desktop_hwnd_cannot_validate_an_older_editor() {
        let mut history = ForegroundHistory::new();
        history.observe(11, Target("11"));
        history.observe(33, Target("33"));
        let current_external = |history: &ForegroundHistory<&'static str>| {
            history.candidates(33).and_then(|mut candidates| candidates.find(|candidate| **candidate != "33")).copied()
        };
        assert_eq!(current_external(&history), Some("11"));
        assert!(!corroborates_foreground(current_external(&history).unwrap(), false, Some("22")));

        history.observe(22, Target("22"));
        assert_eq!(current_external(&history), None);
        history.observe(33, Target("33"));
        assert!(corroborates_foreground(current_external(&history).unwrap(), false, Some("22")));
        assert!(!corroborates_foreground(current_external(&history).unwrap(), false, Some("11")));
    }

    #[test]
    fn delayed_foreground_observation_without_the_pointer_constraint_cannot_grant_a_target() {
        assert!(!corroborates_foreground("22", false, None));
        assert!(corroborates_foreground("22", true, None));
        assert!(corroborates_foreground("22", false, Some("22")));
        assert!(!corroborates_foreground("11", true, Some("22")));
    }

    #[test]
    fn shell_activation_keeps_the_editor_but_an_unidentified_window_clears_it() {
        let mut history = ForegroundHistory::new();
        history.observe(11, Target("old editor"));
        history.observe(22, Target("recent editor"));
        history.observe(33, Shell);
        assert_eq!(history.candidates(33).unwrap().next(), Some(&"recent editor"));

        history.observe(44, Unavailable);
        history.observe(55, Target("desktop"));
        assert_eq!(history.candidates(55).unwrap().collect::<Vec<_>>(), [&"desktop"]);
    }
}
