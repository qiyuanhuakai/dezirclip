use crate::app::ipc_host::DesktopHost;
use dzc_platform::runtime::WaylandPasteTarget;
use std::sync::{Arc, Mutex};
use tauri::{AppHandle, Manager};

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

pub(crate) fn has_target(presenter: Presenter) -> bool {
    TARGETS
        .lock()
        .is_ok_and(|targets| targets[presenter as usize].is_some())
}

pub(crate) fn remember(app: &AppHandle, presenter: Presenter) {
    if !dzc_platform::runtime::is_native_wayland() {
        return;
    }
    let detected = app
        .try_state::<DesktopHost>()
        .and_then(|bridge| bridge.queue_state().ok())
        .and_then(|(instance, epoch)| {
            WaylandPasteTarget::capture(std::process::id()).map(|target| {
                Arc::new(Destination {
                    target,
                    instance,
                    epoch,
                })
            })
        });
    if let Ok(mut targets) = TARGETS.lock() {
        let from_main = matches!(presenter, Presenter::Quick)
            && app
                .get_webview_window("main")
                .is_some_and(|window| window.is_focused().unwrap_or(false));
        targets[presenter as usize] =
            detected.or_else(|| from_main.then(|| targets[0].clone()).flatten());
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
        Presenter::Quick => crate::app::commands::quick_paste_cmd::hide_quick_paste(app.clone())?,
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
