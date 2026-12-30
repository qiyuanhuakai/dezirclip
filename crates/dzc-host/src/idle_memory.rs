//! Coalesce one reclamation pass per burst. No timer runs on a quiet service.
use crate::Host;
use dzc_protocol::wire::Method;
use std::{
    convert::Infallible,
    sync::{Arc, Mutex},
    time::{Duration, Instant},
};
use tokio::sync::Notify;

// Outlive the 5s snapshot lease, quick reopen and successive thumbnail reads.
const QUIET: Duration = Duration::from_secs(10);

#[derive(Default)]
struct State {
    active: usize,
    due: Option<Instant>,
}

#[derive(Default)]
pub(crate) struct IdleMemory {
    state: Mutex<State>,
    wake: Notify,
}

pub(crate) struct RequestGuard<'a>(&'a IdleMemory);

impl Drop for RequestGuard<'_> {
    fn drop(&mut self) {
        let mut state = self.0.state.lock().unwrap_or_else(|e| e.into_inner());
        state.active -= 1;
        self.0.schedule(&mut state);
    }
}

impl IdleMemory {
    pub(crate) fn request(&self, method: Method) -> Option<RequestGuard<'_>> {
        // A resident can keep an event subscription open indefinitely. Status
        // probes neither pin the caches nor start another collection cycle.
        if matches!(
            method,
            Method::EventsSubscribe
                | Method::ServiceStatus
                | Method::Health
                | Method::Capabilities
                | Method::SurfaceCapabilities
                | Method::PrivacyGet
        ) {
            return None;
        }
        let mut state = self.state.lock().unwrap_or_else(|e| e.into_inner());
        state.active += 1;
        state.due = None;
        Some(RequestGuard(self))
    }

    pub(crate) fn changed(&self) {
        self.schedule(&mut self.state.lock().unwrap_or_else(|e| e.into_inner()));
    }

    fn schedule(&self, state: &mut State) {
        if state.active == 0 && state.due.replace(Instant::now() + QUIET).is_none() {
            self.wake.notify_one();
        }
    }

    fn deadline(&self) -> Option<Instant> {
        self.state.lock().unwrap_or_else(|e| e.into_inner()).due
    }

    fn take_due(&self, now: Instant) -> bool {
        let mut state = self.state.lock().unwrap_or_else(|e| e.into_inner());
        if state.due.is_some_and(|deadline| deadline <= now) {
            state.due = None;
            return true;
        }
        false
    }

    fn still_idle(&self) -> bool {
        let state = self.state.lock().unwrap_or_else(|e| e.into_inner());
        state.active == 0 && state.due.is_none()
    }
}

pub(crate) async fn reclaim_when_idle(host: &Arc<Host>) -> Infallible {
    let idle = &host.idle_memory;
    idle.changed();
    loop {
        let Some(deadline) = idle.deadline() else {
            idle.wake.notified().await;
            continue;
        };
        tokio::time::sleep_until(deadline.into()).await;
        if !idle.take_due(Instant::now()) {
            continue;
        }
        let worker = host.clone();
        // Never trim in the listener or hold the request mutex during an OS
        // call. A foreground request that arrived in the meantime takes priority.
        let _ = tokio::task::spawn_blocking(move || {
            if worker.is_stopping() || !worker.idle_memory.still_idle() {
                return;
            }
            if !worker.history.release_idle_memory() {
                worker.idle_memory.changed();
                return;
            }
            #[cfg(any(target_os = "linux", target_os = "windows"))]
            if worker.idle_memory.still_idle() {
                dzc_platform::process_memory::release_unused_pages();
            }
        })
        .await;
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn active_and_overlapping_reads_defer_the_one_idle_pass() {
        let idle = IdleMemory::default();
        idle.changed();
        let first = idle.deadline().unwrap();
        assert!(!idle.take_due(first - Duration::from_millis(1)));
        let a = idle.request(Method::DesktopPrivacyRules).unwrap();
        let b = idle.request(Method::DesktopHistoryOpen).unwrap();
        idle.changed();
        drop(b);
        assert!(!idle.take_due(first + QUIET));
        assert!(!idle.still_idle());
        drop(a);
        let deadline = idle.deadline().unwrap();
        assert!(idle.take_due(deadline));
        assert!(idle.still_idle());
        assert!(!idle.take_due(deadline + QUIET));
        idle.changed();
        assert!(!idle.still_idle());
    }

    #[test]
    fn subscriptions_and_background_status_do_not_keep_a_timer_alive() {
        let idle = IdleMemory::default();
        for method in [
            Method::EventsSubscribe,
            Method::ServiceStatus,
            Method::Health,
            Method::PrivacyGet,
            Method::Capabilities,
            Method::SurfaceCapabilities,
        ] {
            assert!(idle.request(method).is_none());
        }
        assert!(idle.deadline().is_none());
        idle.changed();
        let deadline = idle.deadline().unwrap();
        drop(idle.request(Method::Health));
        assert_eq!(idle.deadline(), Some(deadline));
    }
}
