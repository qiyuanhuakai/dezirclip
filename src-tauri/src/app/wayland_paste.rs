use crate::app::ipc_host::DesktopHost;
use dzc_platform::runtime::WaylandPasteTarget;
use std::sync::{Arc, Mutex};
use std::time::{Duration, Instant};
use tauri::{AppHandle, Manager};
use tokio::sync::oneshot;

#[derive(Clone, Copy)]
pub(crate) enum Presenter {
    Main,
    Quick,
}

struct Destination {
    target: WaylandPasteTarget,
    instance: String,
    epoch: u64,
}

static TARGETS: Mutex<[Option<Arc<Destination>>; 2]> = Mutex::new([None, None]);

fn detect(app: &AppHandle) -> Option<Arc<Destination>> {
    let (instance, epoch) = app.try_state::<DesktopHost>()?.queue_state().ok()?;
    WaylandPasteTarget::capture(std::process::id()).map(|target| {
        Arc::new(Destination {
            target,
            instance,
            epoch,
        })
    })
}

pub(super) struct MainTargetProbe {
    result: oneshot::Receiver<Option<Arc<Destination>>>,
    deadline: Instant,
}

impl MainTargetProbe {
    pub(super) fn start(app: &AppHandle) -> Option<Self> {
        if !dzc_platform::runtime::is_native_wayland() {
            return None;
        }
        let (send, result) = oneshot::channel();
        let app = app.clone();
        let deadline = Instant::now() + Duration::from_millis(200);
        tauri::async_runtime::spawn_blocking(move || {
            if !send.is_closed() && Instant::now() < deadline {
                let destination = detect(&app);
                if Instant::now() < deadline {
                    let _ = send.send(destination);
                }
            }
        });
        Some(Self { result, deadline })
    }

    pub(super) async fn save_if_current(self, current: impl FnOnce() -> bool) {
        let timeout =
            gtk::glib::timeout_future(self.deadline.saturating_duration_since(Instant::now()));
        let destination = tokio::select! {
            biased;
            result = self.result => result.ok().flatten(),
            _ = timeout => None,
        };
        if current() {
            if let Ok(mut targets) = TARGETS.lock() {
                targets[Presenter::Main as usize] = destination;
            }
        }
    }
}

pub(crate) fn has_target(presenter: Presenter) -> bool {
    TARGETS
        .lock()
        .is_ok_and(|targets| targets[presenter as usize].is_some())
}

pub(crate) fn remember_quick(app: &AppHandle) {
    if !dzc_platform::runtime::is_native_wayland() {
        return;
    }
    let detected = detect(app);
    if let Ok(mut targets) = TARGETS.lock() {
        let from_main = app
            .get_webview_window("main")
            .is_some_and(|window| window.is_focused().unwrap_or(false));
        targets[Presenter::Quick as usize] = detected.or_else(|| {
            from_main
                .then(|| targets[Presenter::Main as usize].clone())
                .flatten()
        });
    }
}

pub(crate) async fn finish(
    app: &AppHandle,
    presenter: Presenter,
    instance: String,
    epoch: u64,
) -> Result<bool, String> {
    let destination = TARGETS
        .lock()
        .ok()
        .and_then(|mut targets| targets[presenter as usize].take())
        .filter(|destination| destination.instance == instance && destination.epoch == epoch);
    let bridge = app.state::<DesktopHost>().inner().clone();
    bridge.check_queue_state(&instance, epoch)?;
    match presenter {
        Presenter::Main if destination.is_none() => return Ok(false),
        Presenter::Main => crate::app::window_manager::hide_window_cmd(app.clone())?,
        Presenter::Quick => crate::app::commands::quick_paste_cmd::hide_tauri_quick_paste(app)?,
    }
    let Some(destination) = destination else {
        return Ok(false);
    };
    tauri::async_runtime::spawn_blocking(move || {
        destination
            .target
            .paste(|| bridge.check_queue_state(&instance, epoch).is_ok())
            .is_ok()
    })
    .await
    .map_err(|error| error.to_string())
}
