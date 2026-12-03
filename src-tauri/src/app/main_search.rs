use std::sync::atomic::{AtomicBool, Ordering};
use tauri::{AppHandle, Emitter, Manager, WebviewWindow};

static PENDING: AtomicBool = AtomicBool::new(false);

pub(crate) fn request(app: &AppHandle) {
    PENDING.store(true, Ordering::Release);
    let _ = app.emit_to("main", "focus-search-input", ());
}

#[tauri::command]
pub fn take_main_search_request(window: WebviewWindow) -> bool {
    window.label() == "main" && PENDING.swap(false, Ordering::AcqRel)
}

pub(crate) fn present(app: AppHandle, activation: Option<String>) {
    let ui = app.clone();
    let _ = app.run_on_main_thread(move || {
        if !super::idle_destroyer::ensure_main_window(&ui) {
            return;
        }
        if let Some(window) = ui.get_webview_window("main") {
            #[cfg(target_os = "linux")]
            {
                if !window.is_visible().unwrap_or(false) {
                    super::wayland_paste::remember(&ui, super::wayland_paste::Presenter::Main);
                }
                if let (Some(token), Ok(widget)) = (activation, window.gtk_window()) {
                    use gtk::prelude::GtkWindowExt;
                    widget.set_startup_id(&token);
                }
            }
            #[cfg(not(target_os = "linux"))]
            let _ = (&window, activation);
            match super::window_manager::focus_clipboard_window(ui.clone()) {
                Ok(()) => request(&ui),
                Err(error) => {
                    crate::warn!("Could not show DezirClip search: {error}");
                }
            }
        }
    });
}
